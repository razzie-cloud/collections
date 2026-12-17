package app

import (
	"github.com/razzie-cloud/collections/internal/ingest"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/store"
	"net/http"
)

func (a *Server) connectionRoutes() {
	a.mux.HandleFunc("GET /connections", a.page)
	a.mux.HandleFunc("GET /connections/new", a.page)
	a.mux.HandleFunc("POST /connections/inspect", a.inspectConnection)
	a.mux.HandleFunc("POST /connections/approve", a.approveConnection)
	a.mux.HandleFunc("POST /connections/{gid}/{action}", a.manageConnection)
}
func (a *Server) inspectConnection(w http.ResponseWriter, r *http.Request) {
	var in ingest.Handoff
	if e := decode(r, &in); e != nil {
		a.failure(w, r, e)
		return
	}
	origin := a.cfg.Clients[in.Client]
	if a.cfg.IngestPort == "" || !in.Source.Valid() || !ingest.Token(in.Challenge) || !ingest.Origin(origin) {
		a.failure(w, r, model.ErrInvalid)
		return
	}
	gs, e := a.store.Grants(r.Context(), user(r).ID)
	if e != nil {
		a.failure(w, r, e)
		return
	}
	var previous *store.Grant
	for _, g := range gs {
		if g.Source.Client == in.Client && g.Source.Monitor == in.Monitor && (g.Status == "active" || g.Status == "paused" || g.Status == "stale") {
			previous = &g
			break
		}
	}
	reply(w, 200, map[string]any{"registered_origin": origin, "source": in.Source, "previous": previous})
}
func (a *Server) approveConnection(w http.ResponseWriter, r *http.Request) {
	var in store.Approval
	if e := decode(r, &in); e != nil {
		a.failure(w, r, e)
		return
	}
	if a.cfg.IngestPort == "" {
		a.failure(w, r, model.ErrInvalid)
		return
	}
	callback, e := a.store.Approve(r.Context(), user(r).ID, in, a.cfg.Clients)
	if e != nil {
		a.failure(w, r, e)
		return
	}
	reply(w, 201, map[string]string{"destination": callback})
}
func (a *Server) manageConnection(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision int64 `json:"revision"`
		Confirm  bool  `json:"confirm"`
	}
	if e := decode(r, &in); e != nil {
		a.failure(w, r, e)
		return
	}
	if e := a.store.ManageGrant(r.Context(), user(r).ID, r.PathValue("gid"), in.Revision, r.PathValue("action"), in.Confirm); e != nil {
		a.failure(w, r, e)
		return
	}
	reply(w, 200, map[string]bool{"saved": true})
}
