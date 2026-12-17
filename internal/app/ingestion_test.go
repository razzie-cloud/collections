package app

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/config"
	"github.com/razzie-cloud/collections/internal/health"
	"github.com/razzie-cloud/collections/internal/ingest"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/store"
	"github.com/razzie-cloud/collections/internal/testutil"
)

func TestPrivateIngestionContract(t *testing.T) {
	s := testutil.Storage(t)
	o := uuid.New()
	field := model.Field{ID: uuid.NewString(), Label: "Price", Type: "number", Required: true}
	c, e := s.Create(t.Context(), o, store.Create{RequestID: uuid.NewString(), Name: "Prices", Fields: []model.Field{field}})
	if e != nil {
		t.Fatal(e)
	}
	clients := map[string]string{"watchtower": "https://watchtower.example"}
	h := IngestionHandler(s, clients)
	send := func(path, body, secret string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", "http://collections:8082"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if secret != "" {
			r.Header.Set("Authorization", "Bearer "+secret)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w
	}
	source := ingest.Source{Client: "watchtower", State: ingest.Random(), Monitor: uuid.NewString(), Version: 1, Name: "Price", Trigger: "every"}
	verifier := ingest.Random()
	dest, e := s.Approve(t.Context(), o, store.Approval{Handoff: ingest.Handoff{Source: source, Challenge: ingest.Challenge(verifier)}, CollectionID: c.ID, SchemaRevision: 1, Mapping: ingest.Mapping{{Field: field.ID, Source: "value"}}}, clients)
	if e != nil {
		t.Fatal(e)
	}
	u, _ := url.Parse(dest)
	q, _ := url.ParseQuery(u.Fragment)
	in := ingest.Exchange{Source: source, Code: q.Get("code"), Verifier: verifier, Owner: o.String()}
	raw, _ := json.Marshal(in)
	w := send("/v1/ingest/exchange", string(raw), "", 201)
	var cred ingest.Credential
	if ingest.Object(w.Body.Bytes(), &cred) != nil {
		t.Fatal("response")
	}
	send("/v1/ingest/exchange", string(raw), "", 401)
	control := `{"grant_id":"` + cred.GrantID + `"}`
	send("/v1/ingest/activate", control, cred.Secret, 204)
	event := `{"grant_id":"` + cred.GrantID + `","event_id":"` + uuid.NewString() + `","observed_at":"2026-12-17T12:00:00.000000Z","data":42.75}`
	send("/v1/ingest/append", event, "", 401)
	send("/v1/ingest/append", event, ingest.Random(), 401)
	send("/v1/ingest/append", event, cred.Secret, 204)
	send("/v1/ingest/append", event, cred.Secret, 204)
	send("/v1/ingest/append", strings.Replace(event, "42.75", "42.76", 1), cred.Secret, 409)
	for _, body := range []string{`{"grant_id":"x","grant_id":"x"}`, `{"grant_id":"x","data":{"x":1,"x":2}}`, event + ` {}`, strings.Replace(event, `"grant_id"`, `"Grant_ID"`, 1), strings.Replace(event, `"data":42.75`, `"owner":"`+o.String()+`","data":42.75`, 1)} {
		send("/v1/ingest/append", body, cred.Secret, 400)
	}
	send("/v1/ingest/append?x=1", event, cred.Secret, 400)
	send("/v1/ingest/append", strings.Repeat(" ", ingest.AppendLimit+1), cred.Secret, 413)
	r := httptest.NewRequest("POST", "http://collections:8082/v1/ingest/append", strings.NewReader(event))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Content-Encoding", "gzip")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 415 {
		t.Fatal(w.Code)
	}
	r = httptest.NewRequest("POST", "http://collections:8082/v1/ingest/append", strings.NewReader(event))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Add("Authorization", "Bearer "+cred.Secret)
	r.Header.Add("Authorization", "Bearer "+cred.Secret)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	for _, path := range []string{"/healthz", "/readyz", "/connections", "/static/collections.js"} {
		send(path, `{}`, cred.Secret, 404)
	}
	signer := newTestSigner(t, testOrigin)
	browser, e := New(config.Config{Origin: testOrigin, IngestPort: "8082", Clients: clients}, s, signer.verifier, health.New())
	if e != nil {
		t.Fatal(e)
	}
	r = httptest.NewRequest("POST", testOrigin+"/v1/ingest/append", strings.NewReader(event))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", testOrigin)
	signer.sign(r, testOrigin, o)
	w = httptest.NewRecorder()
	browser.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatal("private route on browser port", w.Code)
	}
	send("/v1/ingest/revoke", control, cred.Secret, 204)
	send("/v1/ingest/append", event, cred.Secret, 401)
	var count int
	if e = s.DB().QueryRow(`SELECT count(*) FROM records WHERE owner=$1`, o).Scan(&count); e != nil || count != 1 {
		t.Fatal(count, e)
	}
}

func TestSignedConnectionOwnership(t *testing.T) {
	s := testutil.Storage(t)
	o, other := uuid.New(), uuid.New()
	field := model.Field{ID: uuid.NewString(), Label: "Value", Type: "number", Required: true}
	c, e := s.Create(t.Context(), o, store.Create{RequestID: uuid.NewString(), Name: "Private destination", Fields: []model.Field{field}})
	if e != nil {
		t.Fatal(e)
	}
	clients := map[string]string{"watchtower": "https://watchtower.example"}
	source := ingest.Source{Client: "watchtower", State: ingest.Random(), Monitor: uuid.NewString(), Version: 1, Name: "Price", Trigger: "every"}
	approval := store.Approval{Handoff: ingest.Handoff{Source: source, Challenge: ingest.Challenge(ingest.Random())}, CollectionID: c.ID, SchemaRevision: 1, Mapping: ingest.Mapping{{Field: field.ID, Source: "value"}}}
	signer := newTestSigner(t, testOrigin)
	signer.admin = true
	h, e := New(config.Config{Origin: testOrigin, IngestPort: "8082", Clients: clients}, s, signer.verifier, health.New())
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(approval)
	r := httptest.NewRequest("POST", testOrigin+"/connections/approve", strings.NewReader(string(raw)))
	r.Header.Set("Origin", testOrigin)
	r.Header.Set("Content-Type", "application/json")
	signer.sign(r, testOrigin, other)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	if out.Code != 404 {
		t.Fatal(out.Code, out.Body.String())
	}
	if gs, e := s.Grants(t.Context(), other); e != nil || len(gs) != 0 {
		t.Fatal(gs, e)
	}
	var n int
	if e = s.DB().QueryRow(`SELECT count(*) FROM ingest_approvals`).Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	// Inspection and cancellation never create pending approvals or grants.
	raw, _ = json.Marshal(approval.Handoff)
	r = httptest.NewRequest("POST", testOrigin+"/connections/inspect", strings.NewReader(string(raw)))
	r.Header.Set("Origin", testOrigin)
	r.Header.Set("Content-Type", "application/json")
	signer.sign(r, testOrigin, o)
	out = httptest.NewRecorder()
	h.ServeHTTP(out, r)
	if out.Code != 200 {
		t.Fatal(out.Code)
	}
	if e = s.DB().QueryRow(`SELECT count(*) FROM ingest_approvals`).Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}
