package ingestfixture

import (
	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/app"
	"github.com/razzie-cloud/collections/internal/config"
	"github.com/razzie-cloud/collections/internal/health"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/store"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

type Fixture struct {
	Public, Private *httptest.Server
	Signer          *Signer
	Store           *store.Store
	Owner           uuid.UUID
	DropReply       atomic.Bool
	Collection      string
	Fields          []string
}

func New(t *testing.T, o uuid.UUID) *Fixture {
	f := &Fixture{Owner: o, Public: httptest.NewUnstartedServer(nil), Private: httptest.NewUnstartedServer(nil)}
	t.Cleanup(f.Public.Close)
	t.Cleanup(f.Private.Close)
	f.Public.URL = "http://" + f.Public.Listener.Addr().String()
	f.Private.URL = "http://" + f.Private.Listener.Addr().String()
	f.Store = store.New(database(t), store.DefaultLimits())
	return f
}
func (f *Fixture) Start(t *testing.T, producer string) {
	signer, v := signer(t, f.Owner, f.Public.URL)
	f.Signer = signer
	clients := map[string]string{"watchtower": producer}
	h, e := app.New(config.Config{Origin: f.Public.URL, LandingOrigin: "https://home.fixture", IngestPort: "8082", Clients: clients}, f.Store, v, health.New())
	if e != nil {
		t.Fatal(e)
	}
	secondStore := store.New(replica(t, f.Store.DB()), store.DefaultLimits())
	second, e := app.New(config.Config{Origin: f.Public.URL, LandingOrigin: "https://home.fixture", IngestPort: "8082", Clients: clients}, secondStore, v, health.New())
	if e != nil {
		t.Fatal(e)
	}
	var requests atomic.Uint64
	f.Public.Config.Handler = signer.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1)%2 == 0 {
			second.ServeHTTP(w, r)
		} else {
			h.ServeHTTP(w, r)
		}
	}))
	firstPrivate := app.IngestionHandler(f.Store, clients)
	secondPrivate := app.IngestionHandler(secondStore, clients)
	private := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1)%2 == 0 {
			secondPrivate.ServeHTTP(w, r)
		} else {
			firstPrivate.ServeHTTP(w, r)
		}
	})
	f.Private.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/ingest/append" && f.DropReply.Swap(false) {
			recorded := httptest.NewRecorder()
			private.ServeHTTP(recorded, r)
			if recorded.Code != 204 {
				t.Errorf("lost response fixture did not commit: %d", recorded.Code)
			}
			panic(http.ErrAbortHandler)
		}
		private.ServeHTTP(w, r)
	})
	f.Public.Start()
	f.Private.Start()
}
func (f *Fixture) CreatePrices(t *testing.T) {
	fields := []model.Field{{ID: uuid.NewString(), Label: "Price", Type: "number", Required: true}, {ID: uuid.NewString(), Label: "Currency", Type: "text", Required: true}, {ID: uuid.NewString(), Label: "Observed", Type: "text", Required: true}}
	c, e := f.Store.Create(t.Context(), f.Owner, store.Create{RequestID: uuid.NewString(), Name: "Prices", Fields: fields})
	if e != nil {
		t.Fatal(e)
	}
	f.Collection = c.ID
	for _, v := range fields {
		f.Fields = append(f.Fields, v.ID)
	}
}
