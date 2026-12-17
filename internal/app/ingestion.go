package app

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/razzie-cloud/collections/internal/ingest"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/store"
)

// IngestionHandler is deliberately independent of Server and its browser mux.
// This handler is installed exclusively on the operator-enabled private listener.
func IngestionHandler(s *store.Store, registry map[string]string) http.Handler {
	clients := map[string]string{}
	for k, v := range registry {
		clients[k] = v
	}
	slots := make(chan struct{}, 16)
	var mu sync.Mutex
	var window time.Time
	attempts := 0
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		fail := func(status int, code string) { reply(w, status, ingest.Failure{Code: code}) }
		if r.Method != "POST" {
			fail(405, "method_not_allowed")
			return
		}
		switch r.URL.Path {
		case "/v1/ingest/exchange", "/v1/ingest/activate", "/v1/ingest/append", "/v1/ingest/revoke":
		default:
			fail(404, "not_found")
			return
		}
		if r.URL.RawQuery != "" || r.URL.ForceQuery || r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" || r.Header.Get("X-Auth-Request-Token") != "" {
			fail(400, "malformed")
			return
		}
		kind, params, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if e != nil || kind != "application/json" || r.Header.Get("Content-Encoding") != "" {
			fail(415, "unsupported")
			return
		}
		for k, v := range params {
			if k != "charset" || !strings.EqualFold(v, "utf-8") {
				fail(415, "unsupported")
				return
			}
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			fail(429, "rate_limited")
			return
		}
		if r.URL.Path == "/v1/ingest/exchange" {
			mu.Lock()
			now := time.Now()
			if now.Sub(window) >= time.Second {
				window = now
				attempts = 0
			}
			attempts++
			limited := attempts > 16
			mu.Unlock()
			if limited {
				fail(429, "rate_limited")
				return
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		limit := int64(ingest.ControlLimit)
		if r.URL.Path == "/v1/ingest/append" {
			limit = ingest.AppendLimit
		}
		raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
		if e != nil {
			var big *http.MaxBytesError
			if errors.As(e, &big) {
				fail(413, "too_large")
			} else {
				fail(400, "malformed")
			}
			return
		}
		var secret string
		if r.URL.Path != "/v1/ingest/exchange" {
			auth := r.Header.Values("Authorization")
			if len(auth) != 1 || !strings.HasPrefix(auth[0], "Bearer ") || !ingest.Token(strings.TrimPrefix(auth[0], "Bearer ")) {
				fail(401, "invalid_credential")
				return
			}
			secret = strings.TrimPrefix(auth[0], "Bearer ")
		} else if len(r.Header.Values("Authorization")) != 0 {
			fail(400, "malformed")
			return
		}
		switch r.URL.Path {
		case "/v1/ingest/exchange":
			var in ingest.Exchange
			if ingest.Object(raw, &in) != nil {
				fail(400, "malformed")
				return
			}
			var out ingest.Credential
			out, e = s.Exchange(ctx, in, clients)
			if e == nil {
				reply(w, 201, out)
				return
			}
		case "/v1/ingest/append":
			var in ingest.Event
			if ingest.Object(raw, &in) != nil {
				fail(400, "malformed")
				return
			}
			e = s.AppendEvent(ctx, in, raw, secret, clients)
		default:
			var in ingest.GrantRequest
			if ingest.Object(raw, &in) != nil {
				fail(400, "malformed")
				return
			}
			action := strings.TrimPrefix(r.URL.Path, "/v1/ingest/")
			e = s.ChannelControl(ctx, in.GrantID, secret, action, clients)
		}
		if e == nil {
			w.WriteHeader(204)
			return
		}
		var fields model.FieldErrors
		switch {
		case errors.Is(e, store.ErrCredential):
			fail(401, "invalid_credential")
		case errors.Is(e, store.ErrPaused):
			fail(409, "paused")
		case errors.Is(e, store.ErrSchema):
			fail(409, "schema_changed")
		case errors.Is(e, store.ErrEvent), errors.Is(e, model.ErrConflict):
			fail(409, "event_conflict")
		case errors.Is(e, model.ErrLimit):
			fail(409, "quota_exceeded")
		case errors.Is(e, store.ErrRecord):
			fail(422, "invalid_record")
		case errors.As(e, &fields):
			bounded := map[string]string{}
			for id := range fields {
				if len(bounded) < 20 && ingest.ID(id) {
					bounded[id] = "invalid_value"
				}
			}
			reply(w, 422, ingest.Failure{Code: "invalid_record", Fields: bounded})
		case errors.Is(e, model.ErrInvalid):
			fail(400, "malformed")
		default:
			fail(503, "unavailable")
		}
	})
}
