package store_test

import (
	"encoding/json"
	"errors"
	"net/url"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/ingest"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/store"
	"github.com/razzie-cloud/collections/internal/testutil"
)

func TestIngestionLifecycle(t *testing.T) {
	s := testutil.Storage(t)
	replica := testutil.Replica(t, s)
	ctx := t.Context()
	o := uuid.New()
	fields := []model.Field{{ID: uuid.NewString(), Label: "Price", Type: "number", Required: true}, {ID: uuid.NewString(), Label: "Currency", Type: "text", Required: true}, {ID: uuid.NewString(), Label: "Observed", Type: "text", Required: true}}
	c, e := s.Create(ctx, o, store.Create{RequestID: uuid.NewString(), Name: "Prices", Fields: fields})
	if e != nil {
		t.Fatal(e)
	}
	clients := map[string]string{"watchtower": "https://watchtower.example"}
	verifier := ingest.Random()
	source := ingest.Source{Client: "watchtower", State: ingest.Random(), Monitor: uuid.NewString(), Version: 1, Name: "Price source", Trigger: "every"}
	price, currency := "price", "currency"
	approval := store.Approval{Handoff: ingest.Handoff{Source: source, Challenge: ingest.Challenge(verifier)}, CollectionID: c.ID, SchemaRevision: 1, Mapping: ingest.Mapping{{Field: fields[0].ID, Source: "key", Key: &price}, {Field: fields[1].ID, Source: "key", Key: &currency}, {Field: fields[2].ID, Source: "observed_at"}}}
	pair := func(a store.Approval) ingest.Credential {
		t.Helper()
		callback, e := s.Approve(ctx, o, a, clients)
		if e != nil {
			t.Fatal(e)
		}
		u, _ := url.Parse(callback)
		q, _ := url.ParseQuery(u.Fragment)
		if u.Scheme+"://"+u.Host+u.Path != clients["watchtower"]+ingest.Callback {
			t.Fatal("callback")
		}
		in := ingest.Exchange{Source: source, Code: q.Get("code"), Verifier: verifier, Owner: o.String()}
		wrong := in
		wrong.Verifier = ingest.Random()
		if _, e = replica.Exchange(ctx, wrong, clients); !errors.Is(e, store.ErrCredential) {
			t.Fatal(e)
		}
		wrong = in
		wrong.Name = "Modified source"
		if _, e = replica.Exchange(ctx, wrong, clients); !errors.Is(e, store.ErrCredential) {
			t.Fatal(e)
		}
		wrong = in
		wrong.Owner = uuid.NewString()
		if _, e = replica.Exchange(ctx, wrong, clients); !errors.Is(e, store.ErrCredential) {
			t.Fatal(e)
		}
		cred, e := replica.Exchange(ctx, in, clients)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = s.Exchange(ctx, in, clients); !errors.Is(e, store.ErrCredential) {
			t.Fatal("code replay", e)
		}
		return cred
	}
	cred := pair(approval)
	event := ingest.Event{GrantID: cred.GrantID, EventID: uuid.NewString(), ObservedAt: "2026-12-17T12:00:00.000000Z", Data: json.RawMessage(`{"price":42.75,"currency":"HUF"}`)}
	raw, _ := json.Marshal(event)
	if e = s.AppendEvent(ctx, event, raw, cred.Secret, clients); !errors.Is(e, store.ErrCredential) {
		t.Fatal("inactive append", e)
	}
	for range 2 {
		if e = s.ChannelControl(ctx, cred.GrantID, cred.Secret, "activate", clients); e != nil {
			t.Fatal(e)
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, st := range []*store.Store{s, replica} {
		wg.Go(func() { errs <- st.AppendEvent(ctx, event, raw, cred.Secret, clients) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	page, e := s.Query(ctx, o, c.ID, store.QueryRequest{SchemaRevision: 1})
	if e != nil || len(page.Records) != 1 {
		t.Fatal(page, e)
	}
	r := page.Records[0]
	if r.Values[fields[0].ID] != "42.75" || r.Values[fields[1].ID] != "HUF" || r.Values[fields[2].ID] != event.ObservedAt {
		t.Fatal(r)
	}
	// Deleting a record and aging ordinary receipts cannot resurrect an event.
	if _, e = s.Write(ctx, o, c.ID, r.ID, store.Write{SchemaRevision: 1, Revision: r.Revision}, true); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB().Exec(`UPDATE receipts SET expires_at=now()-interval '25 hours'`); e != nil {
		t.Fatal(e)
	}
	if e = replica.AppendEvent(ctx, event, raw, cred.Secret, clients); e != nil {
		t.Fatal(e)
	}
	changed := append(append([]byte{}, raw...), byte(' '))
	if e = s.AppendEvent(ctx, event, changed, cred.Secret, clients); !errors.Is(e, store.ErrEvent) {
		t.Fatal(e)
	}
	event.EventID = uuid.NewString()
	raw, _ = json.Marshal(event)
	gs, e := s.Grants(ctx, o)
	if e != nil || len(gs) != 1 || gs[0].Count != 1 {
		t.Fatal(gs, e)
	}
	if e = s.ManageGrant(ctx, uuid.New(), cred.GrantID, gs[0].Revision, "revoke", true); e == nil {
		t.Fatal("foreign grant")
	}
	if e = s.ManageGrant(ctx, o, cred.GrantID, gs[0].Revision, "pause", false); e != nil {
		t.Fatal(e)
	}
	if e = replica.AppendEvent(ctx, event, raw, cred.Secret, clients); !errors.Is(e, store.ErrPaused) {
		t.Fatal(e)
	}
	if e = s.ManageGrant(ctx, o, cred.GrantID, gs[0].Revision+1, "resume", false); e != nil {
		t.Fatal(e)
	}
	// Schema change and its grant suspension commit together.
	c, e = s.Collection(ctx, o, c.ID)
	if e != nil {
		t.Fatal(e)
	}
	in := store.SchemaChange{Revisions: store.Revisions{Revision: c.Revision, SchemaRevision: c.SchemaRevision, DataRevision: c.DataRevision}, Fields: fields}
	p, e := s.PreviewSchema(ctx, o, c.ID, in)
	if e != nil || len(p.AffectedSources) != 1 {
		t.Fatal(p, e)
	}
	in.PreviewDigest = p.Digest
	in.AffectedCount = p.AffectedRows
	if _, e = s.ApplySchema(ctx, o, c.ID, in); e != nil {
		t.Fatal(e)
	}
	if e = replica.AppendEvent(ctx, event, raw, cred.Secret, clients); !errors.Is(e, store.ErrSchema) {
		t.Fatal(e)
	}
	gs, _ = s.Grants(ctx, o)
	approval.SchemaRevision = 2
	approval.Replace = true
	approval.PreviousID = cred.GrantID
	approval.PreviousRevision = gs[0].Revision
	next := pair(approval)
	// A concurrent replacement using the same predecessor becomes stale.
	third := pair(approval)
	if e = s.ChannelControl(ctx, next.GrantID, next.Secret, "activate", clients); e != nil {
		t.Fatal(e)
	}
	if e = replica.ChannelControl(ctx, third.GrantID, third.Secret, "activate", clients); !errors.Is(e, model.ErrConflict) {
		t.Fatal(e)
	}
	if e = s.AppendEvent(ctx, event, raw, cred.Secret, clients); !errors.Is(e, store.ErrCredential) {
		t.Fatal(e)
	}
	event.GrantID = next.GrantID
	raw, _ = json.Marshal(event)
	if e = s.AppendEvent(ctx, event, raw, next.Secret, map[string]string{"watchtower": "https://changed.example"}); !errors.Is(e, store.ErrCredential) {
		t.Fatal(e)
	}
	if e = s.AppendEvent(ctx, event, raw, next.Secret, clients); e != nil {
		t.Fatal(e)
	}
	if e = replica.ChannelControl(ctx, next.GrantID, next.Secret, "revoke", clients); e != nil {
		t.Fatal(e)
	}
	if e = s.AppendEvent(ctx, event, raw, next.Secret, clients); !errors.Is(e, store.ErrCredential) {
		t.Fatal(e)
	}
	c, e = s.Collection(ctx, o, c.ID)
	if e != nil || c.RowCount != 1 {
		t.Fatal(c, e)
	}
	var count int
	if e = s.DB().QueryRow(`SELECT count(*) FROM ingest_receipts`).Scan(&count); e != nil || count != 0 {
		t.Fatal(count, e)
	}
}

func TestIngestionExpiryAndAtomicRollback(t *testing.T) {
	base := testutil.Storage(t)
	limits := store.DefaultLimits()
	limits.MaxOwnerBytes = 512
	limits.MaxRows = 1
	s := store.New(base.DB(), limits)
	ctx := t.Context()
	o := uuid.New()
	field := model.Field{ID: uuid.NewString(), Label: "Value", Type: "number", Required: true}
	c, e := s.Create(ctx, o, store.Create{RequestID: uuid.NewString(), Name: "Numbers", Fields: []model.Field{field}})
	if e != nil {
		t.Fatal(e)
	}
	clients := map[string]string{"watchtower": "https://watchtower.example"}
	source := ingest.Source{Client: "watchtower", State: ingest.Random(), Monitor: uuid.NewString(), Version: 1, Name: "Numbers", Trigger: "every"}
	verifier := ingest.Random()
	approval := store.Approval{Handoff: ingest.Handoff{Source: source, Challenge: ingest.Challenge(verifier)}, CollectionID: c.ID, SchemaRevision: 1, Mapping: ingest.Mapping{{Field: field.ID, Source: "value"}}}
	exchange := func() ingest.Exchange {
		dest, e := s.Approve(ctx, o, approval, clients)
		if e != nil {
			t.Fatal(e)
		}
		u, _ := url.Parse(dest)
		q, _ := url.ParseQuery(u.Fragment)
		return ingest.Exchange{Source: source, Owner: o.String(), Verifier: verifier, Code: q.Get("code")}
	}
	expired := exchange()
	if _, e = s.DB().Exec(`UPDATE ingest_approvals SET expires_at=clock_timestamp()-interval '1 second'`); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Exchange(ctx, expired, clients); !errors.Is(e, store.ErrCredential) {
		t.Fatal(e)
	}
	expired = exchange()
	cred, e := s.Exchange(ctx, expired, clients)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB().Exec(`UPDATE ingest_grants SET created_at=clock_timestamp()-interval '11 minutes'`); e != nil {
		t.Fatal(e)
	}
	if e = s.ChannelControl(ctx, cred.GrantID, cred.Secret, "activate", clients); !errors.Is(e, store.ErrCredential) {
		t.Fatal(e)
	}
	fresh := exchange()
	cred, e = s.Exchange(ctx, fresh, clients)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.ChannelControl(ctx, cred.GrantID, cred.Secret, "activate", clients); e != nil {
		t.Fatal(e)
	}
	event := ingest.Event{GrantID: cred.GrantID, EventID: uuid.NewString(), ObservedAt: "2026-12-17T12:00:00.000000Z", Data: json.RawMessage(`0.0000001`)}
	send := func() error {
		raw, _ := json.Marshal(event)
		return s.AppendEvent(ctx, event, raw, cred.Secret, clients)
	}
	if e = send(); e == nil {
		t.Fatal("precision loss accepted")
	}
	event.Data = json.RawMessage(`42.75`)
	if _, e = s.DB().Exec(`UPDATE owner_usage SET logical_bytes=$2 WHERE owner=$1`, o, limits.MaxOwnerBytes); e != nil {
		t.Fatal(e)
	}
	if e = send(); !errors.Is(e, model.ErrLimit) {
		t.Fatal(e)
	}
	var rows, receipts, count int
	if e = s.DB().QueryRow(`SELECT (SELECT count(*) FROM records),(SELECT count(*) FROM ingest_receipts),(SELECT accepted_count FROM ingest_grants WHERE id=$1)`, cred.GrantID).Scan(&rows, &receipts, &count); e != nil || rows != 0 || receipts != 0 || count != 0 {
		t.Fatal(rows, receipts, count, e)
	}
	if _, e = s.DB().Exec(`UPDATE owner_usage SET logical_bytes=0 WHERE owner=$1`, o); e != nil {
		t.Fatal(e)
	}
	if e = send(); e != nil {
		t.Fatal(e)
	}
	event.EventID = uuid.NewString()
	if e = send(); !errors.Is(e, model.ErrLimit) {
		t.Fatal("configured ingestion row limit", e)
	}
	c, e = s.Collection(ctx, o, c.ID)
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.ChangeCollection(ctx, o, c.ID, store.Revisions{Revision: c.Revision, SchemaRevision: c.SchemaRevision, DataRevision: c.DataRevision, Confirm: true}, "", true)
	if e != nil {
		t.Fatal(e)
	}
	if e = send(); !errors.Is(e, store.ErrCredential) {
		t.Fatal("deleted destination", e)
	}
	if e = s.DB().QueryRow(`SELECT count(*) FROM ingest_grants`).Scan(&count); e != nil || count != 0 {
		t.Fatal(count, e)
	}
}
