package app

import (
	"aidanwoods.dev/go-paseto"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/config"
	"github.com/razzie-cloud/collections/internal/gatewayidentity"
	"github.com/razzie-cloud/collections/internal/health"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/store"
	"github.com/razzie-cloud/collections/internal/testutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testOrigin = "https://collections.example"
const testIssuer = "https://auth.example"

type testSigner struct {
	admin    bool
	key      paseto.V4AsymmetricSecretKey
	id       string
	now      time.Time
	verifier *gatewayidentity.Verifier
}

func newTestSigner(t *testing.T, audience string) testSigner {
	t.Helper()
	s := testSigner{key: paseto.NewV4AsymmetricSecretKey(), now: time.Now().UTC().Truncate(time.Second)}
	id := sha256.Sum256(s.key.Public().ExportBytes())
	s.id = hex.EncodeToString(id[:16])
	discovery := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": testIssuer, "expires_at": s.now.Add(5 * time.Minute),
			"keys": []map[string]any{{
				"kid": s.id, "public_key": s.key.Public().ExportHex(),
				"not_before": s.now.Add(-time.Minute), "expires_at": s.now.Add(time.Hour),
			}},
		})
	}))
	t.Cleanup(discovery.Close)
	var err error
	s.verifier, err = gatewayidentity.New(t.Context(), discovery.URL, audience)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (s testSigner) sign(r *http.Request, audience string, owner uuid.UUID) {
	token := paseto.NewToken()
	token.SetIssuer(testIssuer)
	token.SetAudience(audience)
	token.SetSubject(owner.String())
	token.SetIssuedAt(s.now)
	token.SetNotBefore(s.now)
	token.SetExpiration(s.now.Add(time.Minute))
	token.SetString("name", "Alice")
	token.SetString("method", r.Method)
	token.SetString("uri", r.URL.RequestURI())
	_ = token.Set("admin", s.admin)
	token.SetFooter([]byte(s.id))
	r.Header.Set(gatewayidentity.Header, token.V4Sign(s.key, nil))
	r.Header.Set("X-Auth-Request-User", owner.String())
	r.Header.Set("X-Auth-Request-Name", "Alice")
}

func TestProtectedBoundaries(t *testing.T) {
	signer := newTestSigner(t, testOrigin)
	handler, e := New(config.Config{Origin: testOrigin}, nil, signer.verifier, health.New())
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		method, path, origin, body string
		signed                     bool
		want                       int
	}{
		{"GET", "/static/collections.js", "", "", false, 200}, {"POST", "/static/collections.js", testOrigin, "{}", false, 405}, {"GET", "/collections", "", "", false, 401},
		{"GET", "/healthz", "", "", true, 404}, {"POST", "/collections", "https://other.example", "{}", true, 403},
		{"POST", "/collections", testOrigin, `{"name":"x","name":"y"}`, true, 422}, {"POST", "/collections", testOrigin, strings.Repeat("x", 600000), true, 413},
	} {
		t.Run(tc.path+tc.body[:min(len(tc.body), 20)], func(t *testing.T) {
			r := httptest.NewRequest(tc.method, testOrigin+tc.path, strings.NewReader(tc.body))
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Auth-Request-User", uuid.NewString())
			if tc.signed {
				signer.sign(r, testOrigin, uuid.New())
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("%d: %s", w.Code, w.Body.String())
			}
		})
	}
}
func TestSignedOwnersIncludingAdmin(t *testing.T) {
	s := testutil.Storage(t)
	signer := newTestSigner(t, testOrigin)
	h, e := New(config.Config{Origin: testOrigin, LandingOrigin: "https://home.example"}, s, signer.verifier, health.New())
	if e != nil {
		t.Fatal(e)
	}
	owner, other := uuid.New(), uuid.New()
	field := model.Field{ID: uuid.NewString(), Label: "Device", Type: "text"}
	c, e := s.Create(t.Context(), owner, store.Create{RequestID: uuid.NewString(), Name: "Private", Fields: []model.Field{field}})
	if e != nil {
		t.Fatal(e)
	}
	record, e := s.Write(t.Context(), owner, c.ID, "", store.Write{RequestID: uuid.NewString(), SchemaRevision: 1, Values: model.Values{field.ID: "secret"}}, false)
	if e != nil {
		t.Fatal(e)
	}
	view, e := s.SaveView(t.Context(), owner, c.ID, "", store.ViewWrite{Name: "Private", SchemaRevision: 1, Query: store.Query{}}, false)
	if e != nil {
		t.Fatal(e)
	}
	paths := []struct{ method, path, body string }{{"GET", "/collections/" + c.ID, ""}, {"POST", "/collections/" + c.ID + "/query", `{"schema_revision":1,"query":{}}`}, {"GET", "/collections/" + c.ID + "/records/" + record.ID, ""}, {"PATCH", "/collections/" + c.ID + "/records/" + record.ID, `{"revision":1,"schema_revision":1,"values":{}}`}, {"DELETE", "/collections/" + c.ID, `{"revision":1,"schema_revision":1,"data_revision":2,"confirm":true}`}, {"DELETE", "/collections/" + c.ID + "/views/" + view.ID, `{"revision":1,"schema_revision":1}`}, {"POST", "/collections/" + c.ID + "/export", `{"schema_revision":1,"query":{},"format":"json"}`}}
	for _, admin := range []bool{false, true} {
		for _, tc := range paths {
			r := httptest.NewRequest(tc.method, testOrigin+tc.path, strings.NewReader(tc.body))
			r.Header.Set("Origin", testOrigin)
			r.Header.Set("Content-Type", "application/json")
			signer.sign(r, testOrigin, other)
			if admin {
				token := paseto.NewToken()
				token.SetIssuer(testIssuer)
				token.SetAudience(testOrigin)
				token.SetSubject(other.String())
				token.SetIssuedAt(signer.now)
				token.SetNotBefore(signer.now)
				token.SetExpiration(signer.now.Add(time.Minute))
				token.SetString("name", "Alice")
				token.SetString("method", r.Method)
				token.SetString("uri", r.URL.RequestURI())
				_ = token.Set("admin", true)
				token.SetFooter([]byte(signer.id))
				r.Header.Set(gatewayidentity.Header, token.V4Sign(signer.key, nil))
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 404 || strings.Contains(w.Body.String(), "secret") {
				t.Fatalf("foreign admin=%v %s: %d %s", admin, tc.path, w.Code, w.Body.String())
			}
		}
	}
	// A real production page and its HTMX fragment both render with translated account copy.
	for _, fragment := range []bool{false, true} {
		r := httptest.NewRequest("GET", testOrigin+"/collections/"+c.ID, nil)
		r.Header.Set("Accept-Language", "hu-HU")
		if fragment {
			r.Header.Set("HX-Request", "true")
		}
		signer.sign(r, testOrigin, owner)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "Gyűjtemények") || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Body.String())
		}
		if fragment && strings.Contains(w.Body.String(), "<header") {
			t.Fatal("outer shell duplicated")
		}
	}
}
