// Package app serves authenticated, owner-scoped Collections browser handlers.
package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/razzie-cloud/collections/internal/config"
	"github.com/razzie-cloud/collections/internal/gatewayidentity"
	"github.com/razzie-cloud/collections/internal/health"
	"github.com/razzie-cloud/collections/internal/logging"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/store"
	"github.com/razzie-cloud/collections/internal/transfer"
	"github.com/razzie-cloud/collections/internal/web"
	"io"
	"log/slog"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type Server struct {
	cfg      config.Config
	store    *store.Store
	verifier *gatewayidentity.Verifier
	health   *health.Monitor
	host     string
	mux      *http.ServeMux
}
type identityKey struct{}
type identity struct {
	ID    uuid.UUID
	Name  string
	Admin bool
}

func user(r *http.Request) identity { return r.Context().Value(identityKey{}).(identity) }
func language(r *http.Request) web.Language {
	return web.SelectLanguage(strings.Join(r.Header.Values("Accept-Language"), ","))
}
func New(cfg config.Config, s *store.Store, v *gatewayidentity.Verifier, h *health.Monitor) (http.Handler, error) {
	u, e := url.Parse(cfg.Origin)
	if e != nil || u.Host == "" || v == nil {
		return nil, errors.New("Collections requires origin and signed identity")
	}
	a := &Server{cfg, s, v, h, u.Host, http.NewServeMux()}
	a.connectionRoutes()
	a.mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/collections", 303) })
	a.mux.HandleFunc("GET /collections", a.page)
	a.mux.HandleFunc("GET /collections/{id}", a.page)
	a.mux.HandleFunc("GET /views/new", a.page)
	a.mux.HandleFunc("GET /views/{vid}", a.page)
	a.mux.HandleFunc("POST /views", a.relationalWrite)
	a.mux.HandleFunc("PATCH /views/{vid}", a.relationalWrite)
	a.mux.HandleFunc("DELETE /views/{vid}", a.relationalWrite)
	a.mux.HandleFunc("POST /views/query", a.relationalQuery)
	a.mux.HandleFunc("POST /views/export", a.relationalQuery)
	a.mux.HandleFunc("POST /collections", a.create)
	a.mux.HandleFunc("PATCH /collections/{id}", a.changeCollection)
	a.mux.HandleFunc("DELETE /collections/{id}", a.changeCollection)
	a.mux.HandleFunc("POST /collections/{id}/schema/{action}", a.schema)
	a.mux.HandleFunc("POST /collections/{id}/query", a.query)
	a.mux.HandleFunc("POST /collections/{id}/records", a.writeRecord)
	a.mux.HandleFunc("GET /collections/{id}/records/{rid}", a.record)
	a.mux.HandleFunc("PATCH /collections/{id}/records/{rid}", a.writeRecord)
	a.mux.HandleFunc("DELETE /collections/{id}/records/{rid}", a.writeRecord)
	a.mux.HandleFunc("POST /collections/{id}/views", a.writeView)
	a.mux.HandleFunc("PATCH /collections/{id}/views/{vid}", a.writeView)
	a.mux.HandleFunc("DELETE /collections/{id}/views/{vid}", a.writeView)
	a.mux.HandleFunc("POST /collections/new/import/{action}", a.importData)
	a.mux.HandleFunc("POST /collections/{id}/import/{action}", a.importData)
	a.mux.HandleFunc("POST /collections/{id}/export", a.export)
	return logging.Middleware(a), nil
}
func (a *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	if strings.HasPrefix(r.URL.Path, "/connections") {
		w.Header().Set("Referrer-Policy", "no-referrer")
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; form-action 'self'; base-uri 'none'; object-src 'none'; frame-ancestors 'none'")
	if r.Host != a.host {
		h := r.Host
		if v, _, e := net.SplitHostPort(h); e == nil {
			h = v
		}
		ip := net.ParseIP(h)
		if (h == "localhost" || ip != nil && (ip.IsLoopback() || ip.IsPrivate())) && a.health.Handle(w, r) {
			return
		}
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/static/") {
		logging.SetRoute(r.Context(), "/static/")
		web.ServeStatic(w, r)
		return
	}
	_, pattern := a.mux.Handler(r)
	timeout := 15 * time.Second
	if strings.HasSuffix(pattern, "/import/{action}") && strings.HasSuffix(r.URL.Path, "/apply") {
		timeout = 10 * time.Minute
		rc := http.NewResponseController(w)
		_ = rc.SetReadDeadline(time.Now().Add(timeout))
		_ = rc.SetWriteDeadline(time.Now().Add(timeout))
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	r = r.WithContext(ctx)
	w.Header().Set("Content-Language", language(r).Tag())
	w.Header().Set("Vary", "Accept-Language")
	logging.SetRoute(ctx, pattern)
	if a.verifier.Verify(r, false) != nil {
		w.Header().Set("HX-Refresh", "true")
		a.error(w, r, 401, "Your cloud session expired. Reload to sign in again.", nil)
		return
	}
	id, e := uuid.Parse(r.Header.Get("X-Auth-Request-User"))
	if e != nil || id == uuid.Nil {
		a.error(w, r, 403, "Verified identity required.", nil)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != a.cfg.Origin {
			a.error(w, r, 403, "Submit this change from Collections.", nil)
			return
		}
		limit := int64(512 << 10)
		if strings.Contains(pattern, "/import/") {
			// Allow multipart framing and metadata separately from file bytes.
			const overhead = 128 << 10
			limit = min(a.store.MaxOwnerBytes(), math.MaxInt64-overhead) + overhead
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
	}
	a.mux.ServeHTTP(w, r.WithContext(context.WithValue(ctx, identityKey{}, identity{id, r.Header.Get("X-Auth-Request-Name"), a.verifier.IsAdmin(r)})))
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func (a *Server) error(w http.ResponseWriter, r *http.Request, status int, message string, fields model.FieldErrors) {
	translated := model.FieldErrors{}
	for k, v := range fields {
		translated[k] = language(r).T(v)
	}
	reply(w, status, map[string]any{"error": language(r).T(message), "fields": translated})
}
func (a *Server) failure(w http.ResponseWriter, r *http.Request, e error) {
	var dependency *store.DependencyError
	if errors.As(e, &dependency) {
		reply(w, 409, map[string]any{"error": language(r).T("Cannot delete collection"), "dependencies": dependency.Views})
		return
	}
	var importPreview *transfer.Preview
	if errors.As(e, &importPreview) {
		reply(w, 422, map[string]any{"error": language(r).T("The import contains invalid rows."), "preview": localizePreview(*importPreview, language(r))})
		return
	}
	status, message := 500, "Collections could not load or save this change. Try again."
	var fields model.FieldErrors
	var tooBig *http.MaxBytesError
	var pg *pgconn.PgError
	switch {
	case errors.As(e, &tooBig):
		status, message = 413, "The request is too large."
	case errors.Is(e, sql.ErrNoRows):
		status, message = 404, "This collection, record or view is unavailable."
	case errors.As(e, &fields):
		status, message = 422, "Check the highlighted fields."
	case errors.Is(e, model.ErrInvalid):
		status, message = 422, "Check the fields and submitted values."
	case errors.Is(e, model.ErrConflict), errors.Is(e, context.DeadlineExceeded):
		status, message = 409, "The saved data changed. Your draft is kept. Reload before trying again."
	case errors.Is(e, model.ErrLimit):
		status, message = 422, "This operation exceeds a collection or account limit."
	case errors.As(e, &pg) && (pg.Code == "57014" || pg.Code == "55P03" || pg.Code == "40001"):
		status, message = 409, "The operation timed out or conflicted. Request a new preview."
	default:
		logging.Fail(r.Context(), slog.LevelError, "collections_state", e)
	}
	a.error(w, r, status, message, fields)
}
func decode(r *http.Request, dst any) error {
	kind, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || kind != "application/json" {
		return model.ErrInvalid
	}
	raw, e := io.ReadAll(r.Body)
	if e != nil {
		return e
	}
	return model.Decode(raw, dst)
}
func (a *Server) create(w http.ResponseWriter, r *http.Request) {
	var in store.Create
	if e := decode(r, &in); e != nil {
		a.failure(w, r, e)
		return
	}
	c, e := a.store.Create(r.Context(), user(r).ID, in)
	if e != nil {
		a.failure(w, r, e)
		return
	}
	reply(w, 201, c)
}
func (a *Server) changeCollection(w http.ResponseWriter, r *http.Request) {
	var in struct {
		store.Revisions
		Name string `json:"name"`
	}
	if e := decode(r, &in); e != nil {
		a.failure(w, r, e)
		return
	}
	c, e := a.store.ChangeCollection(r.Context(), user(r).ID, r.PathValue("id"), in.Revisions, in.Name, r.Method == "DELETE")
	if e != nil {
		a.failure(w, r, e)
		return
	}
	reply(w, 200, c)
}
func (a *Server) schema(w http.ResponseWriter, r *http.Request) {
	var in store.SchemaChange
	if e := decode(r, &in); e != nil {
		a.failure(w, r, e)
		return
	}
	var out any
	var e error
	switch r.PathValue("action") {
	case "preview":
		out, e = a.store.PreviewSchema(r.Context(), user(r).ID, r.PathValue("id"), in)
	case "apply":
		out, e = a.store.ApplySchema(r.Context(), user(r).ID, r.PathValue("id"), in)
	default:
		http.NotFound(w, r)
		return
	}
	if e != nil {
		a.failure(w, r, e)
		return
	}
	reply(w, 200, out)
}
func (a *Server) query(w http.ResponseWriter, r *http.Request) {
	var in store.QueryRequest
	if e := decode(r, &in); e != nil {
		a.failure(w, r, e)
		return
	}
	p, e := a.store.Query(r.Context(), user(r).ID, r.PathValue("id"), in)
	if e != nil {
		a.failure(w, r, e)
		return
	}
	reply(w, 200, p)
}
func (a *Server) record(w http.ResponseWriter, r *http.Request) {
	record, e := a.store.Record(r.Context(), user(r).ID, r.PathValue("id"), r.PathValue("rid"))
	if e != nil {
		a.failure(w, r, e)
		return
	}
	reply(w, 200, record)
}
func (a *Server) writeRecord(w http.ResponseWriter, r *http.Request) {
	var in store.Write
	if e := decode(r, &in); e != nil {
		a.failure(w, r, e)
		return
	}
	record, e := a.store.Write(r.Context(), user(r).ID, r.PathValue("id"), r.PathValue("rid"), in, r.Method == "DELETE")
	if e != nil {
		a.failure(w, r, e)
		return
	}
	reply(w, 200, record)
}
func (a *Server) writeView(w http.ResponseWriter, r *http.Request) {
	var in store.ViewWrite
	if e := decode(r, &in); e != nil {
		a.failure(w, r, e)
		return
	}
	v, e := a.store.SaveView(r.Context(), user(r).ID, r.PathValue("id"), r.PathValue("vid"), in, r.Method == "DELETE")
	if e != nil {
		a.failure(w, r, e)
		return
	}
	reply(w, 200, v)
}
func sample(file io.Reader, digest, format string, fields []model.Field, mapping map[string]string, infer bool) (transfer.Preview, error) {
	reader, e := transfer.Open(file, format, fields, mapping, infer)
	if e != nil {
		return transfer.Preview{}, e
	}
	_, p, e := reader.Batch()
	p.FileDigest = digest
	return p, e
}

func (a *Server) importData(w http.ResponseWriter, r *http.Request) {
	mr, e := r.MultipartReader()
	if e != nil {
		a.failure(w, r, model.ErrInvalid)
		return
	}
	var meta []byte
	var digest string
	file, e := os.CreateTemp("", "collections-import-*")
	if e != nil {
		a.failure(w, r, e)
		return
	}
	defer os.Remove(file.Name())
	defer file.Close()
	seen := map[string]bool{}
	for {
		p, e := mr.NextPart()
		if e == io.EOF {
			break
		}
		if e != nil {
			a.failure(w, r, e)
			return
		}
		name := p.FormName()
		if seen[name] || (name != "file" && name != "metadata") {
			a.failure(w, r, model.ErrInvalid)
			return
		}
		seen[name] = true
		if name == "file" {
			var dst io.Writer = file
			h := sha256.New()
			if r.PathValue("action") == "preview" {
				dst = io.MultiWriter(file, h)
			}
			n, err := io.Copy(dst, io.LimitReader(p, min(a.store.MaxOwnerBytes(), math.MaxInt64-1)+1))
			if err != nil {
				a.failure(w, r, err)
				return
			}
			if n > a.store.MaxOwnerBytes() {
				a.error(w, r, 413, "The request is too large.", nil)
				return
			}
			if _, err = file.Seek(0, io.SeekStart); err != nil {
				a.failure(w, r, err)
				return
			}
			digest = hex.EncodeToString(h.Sum(nil))
			continue
		}
		const limit = 64 << 10
		meta, e = io.ReadAll(io.LimitReader(p, limit+1))
		if e != nil {
			a.failure(w, r, e)
			return
		}
		if len(meta) > limit {
			a.error(w, r, 413, "The request is too large.", nil)
			return
		}
	}
	if !seen["file"] || !seen["metadata"] {
		a.failure(w, r, model.ErrInvalid)
		return
	}
	if r.PathValue("id") == "" {
		a.createFromFile(w, r, meta, digest, file)
		return
	}
	var in store.Import
	if model.Decode(meta, &in) != nil {
		a.failure(w, r, model.ErrInvalid)
		return
	}
	if r.PathValue("action") == "apply" {
		result, e := a.store.ImportFile(r.Context(), user(r).ID, r.PathValue("id"), in, file)
		if e != nil {
			a.failure(w, r, e)
			return
		}
		reply(w, 201, result)
		return
	}
	if r.PathValue("action") != "preview" {
		http.NotFound(w, r)
		return
	}
	c, e := a.store.Collection(r.Context(), user(r).ID, r.PathValue("id"))
	if e != nil {
		a.failure(w, r, e)
		return
	}
	if in.SchemaRevision != c.SchemaRevision {
		a.failure(w, r, model.ErrConflict)
		return
	}
	p, e := sample(file, digest, in.Format, c.Fields, in.Mapping, false)
	if e != nil {
		a.failure(w, r, e)
		return
	}
	reply(w, 200, localizePreview(p, language(r)))
}

func (a *Server) createFromFile(w http.ResponseWriter, r *http.Request, meta []byte, digest string, file *os.File) {
	var in store.CreateImport
	if model.Decode(meta, &in) != nil {
		a.failure(w, r, model.ErrInvalid)
		return
	}
	switch r.PathValue("action") {
	case "preview":
		p, e := sample(file, digest, in.Format, nil, nil, true)
		if errors.Is(e, model.ErrInvalid) {
			a.error(w, r, 422, "Check the file format. Use distinct, nonempty field names and include at least one record.", nil)
			return
		}
		if e != nil {
			a.failure(w, r, e)
			return
		}
		// Send structured samples as strings to keep their numbers exact in the browser.
		for _, row := range p.Sample {
			for _, f := range p.Fields {
				if f.Type == "json" && row[f.ID] != nil {
					row[f.ID] = model.Display(f, row[f.ID])
				}
			}
		}
		reply(w, 200, localizePreview(p, language(r)))
	case "apply":
		c, e := a.store.CreateFromUpload(r.Context(), user(r).ID, in, file)
		if e != nil {
			a.failure(w, r, e)
			return
		}
		reply(w, 201, c)
	default:
		http.NotFound(w, r)
	}
}

func localizePreview(p transfer.Preview, l web.Language) transfer.Preview {
	for i := range p.Errors {
		for id, message := range p.Errors[i].Fields {
			p.Errors[i].Fields[id] = l.T(message)
		}
	}
	return p
}
func (a *Server) export(w http.ResponseWriter, r *http.Request) {
	var in struct {
		store.QueryRequest
		Format string `json:"format"`
	}
	if e := decode(r, &in); e != nil {
		a.failure(w, r, e)
		return
	}
	if in.Format != "json" && in.Format != "csv" {
		a.failure(w, r, model.ErrInvalid)
		return
	}
	out := &download{ResponseWriter: w, format: in.Format}
	if e := a.store.Export(r.Context(), user(r).ID, r.PathValue("id"), in.QueryRequest, in.Format, out); e != nil {
		if out.started {
			logging.Fail(r.Context(), slog.LevelError, "export_incomplete", e)
			panic(http.ErrAbortHandler)
		}
		a.failure(w, r, e)
	}
}

type download struct {
	http.ResponseWriter
	format  string
	started bool
}

func (d *download) Write(b []byte) (int, error) {
	if !d.started {
		d.started = true
		kind := "application/json"
		if d.format == "csv" {
			kind = "text/csv"
			d.Header().Set("X-CSV-Text-Policy", "Formula-like text is prefixed with an apostrophe")
		}
		d.Header().Set("Content-Type", kind+"; charset=utf-8")
		d.Header().Set("Content-Disposition", `attachment; filename="collections.`+d.format+`"`)
	}
	return d.ResponseWriter.Write(b)
}

type pageData struct {
	Views   []store.RelationalView `json:"views"`
	View    *store.RelationalView  `json:"view"`
	NewView bool                   `json:"new_view"`

	Collections      []store.Collection `json:"collections"`
	Collection       *store.Collection  `json:"collection"`
	ConnectionScreen string             `json:"connection_screen,omitempty"`
	Grants           []store.Grant      `json:"grants,omitempty"`
}
type view struct {
	MaxJoins      int
	MaxOwnerBytes int64
	web.Language
	Title, State, Home, Account, Current string
	User                                 identity
	Collections                          []store.Collection
	Views                                []store.RelationalView
	Overview                             bool
	ConnectionScreen                     string
}

func (a *Server) page(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Accept") == "application/json" && r.PathValue("id") != "" {
		c, e := a.store.Collection(r.Context(), user(r).ID, r.PathValue("id"))
		if e != nil {
			a.failure(w, r, e)
			return
		}
		w.Header().Set("Vary", "Accept-Language, Accept")
		reply(w, 200, c)
		return
	}
	d := pageData{}
	var e error
	title := language(r).T("Overview")
	if r.URL.Path == "/connections" || r.URL.Path == "/connections/new" {
		d.ConnectionScreen = "list"
		title = language(r).T("Connections")
		if r.URL.Path == "/connections/new" {
			d.ConnectionScreen = "approval"
			title = language(r).T("Approve connection")
		} else {
			d.Grants, e = a.store.Grants(r.Context(), user(r).ID)
			if e != nil {
				a.failure(w, r, e)
				return
			}
		}
	}
	id := r.PathValue("id")
	d.NewView = r.URL.Path == "/views/new"
	if vid := r.PathValue("vid"); vid != "" {
		v, err := a.store.RelationalView(r.Context(), user(r).ID, vid)
		if err != nil {
			a.failure(w, r, err)
			return
		}
		if r.Header.Get("Accept") == "application/json" {
			w.Header().Set("Vary", "Accept-Language, Accept")
			reply(w, 200, v)
			return
		}
		d.View = &v
		title = v.Name
	}
	if d.NewView {
		title = language(r).T("Create view")
	}
	if id != "" {
		c, err := a.store.Collection(r.Context(), user(r).ID, id)
		if err != nil {
			a.failure(w, r, err)
			return
		}
		d.Collection = &c
		title = c.Name
	}
	d.Collections, e = a.store.Collections(r.Context(), user(r).ID)
	if e != nil {
		a.failure(w, r, e)
		return
	}
	d.Views, e = a.store.RelationalViews(r.Context(), user(r).ID)
	if e != nil {
		a.failure(w, r, e)
		return
	}
	raw, _ := json.Marshal(d)
	v := view{MaxJoins: a.store.MaxJoins(), MaxOwnerBytes: a.store.MaxOwnerBytes(), Language: language(r), Title: title, State: string(raw), Home: a.cfg.LandingOrigin, Account: a.verifier.AccountURL(a.cfg.LandingOrigin), Current: id, User: user(r), Collections: d.Collections, Views: d.Views}
	v.Overview = id == "" && d.View == nil && !d.NewView && d.ConnectionScreen == ""
	v.ConnectionScreen = d.ConnectionScreen
	fragment := r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true"
	var out bytes.Buffer
	if e = web.Render(&out, v, fragment); e != nil {
		a.failure(w, r, e)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Vary", "Accept-Language, Accept, HX-Request, HX-History-Restore-Request")
	if fragment {
		w.Header().Set("HX-Push-Url", r.URL.RequestURI())
	}
	_, _ = w.Write(out.Bytes())
}
