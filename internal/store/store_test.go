package store_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/store"
	"github.com/razzie-cloud/collections/internal/testutil"
	"github.com/razzie-cloud/collections/internal/transfer"
	"sync"
	"testing"
	"time"
)

func must[T any](t *testing.T, v T, e error) T {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func create(t *testing.T, s *store.Store, o uuid.UUID, fields []model.Field) store.Collection {
	t.Helper()
	v, e := s.Create(t.Context(), o, store.Create{RequestID: uuid.NewString(), Name: "Batteries", Fields: fields})
	return must(t, v, e)
}
func fields() []model.Field {
	return []model.Field{{ID: uuid.NewString(), Label: "Device", Type: "text", Required: true}, {ID: uuid.NewString(), Label: "Date", Type: "date"}, {ID: uuid.NewString(), Label: "Capacity", Type: "number"}}
}
func write(t *testing.T, s *store.Store, o uuid.UUID, c store.Collection, v model.Values) store.Record {
	t.Helper()
	r, e := s.Write(t.Context(), o, c.ID, "", store.Write{RequestID: uuid.NewString(), SchemaRevision: c.SchemaRevision, Values: v}, false)
	return must(t, r, e)
}
func rev(c store.Collection) store.Revisions {
	return store.Revisions{Revision: c.Revision, SchemaRevision: c.SchemaRevision, DataRevision: c.DataRevision}
}
func current(t *testing.T, s *store.Store, o uuid.UUID, id string) store.Collection {
	c, e := s.Collection(t.Context(), o, id)
	return must(t, c, e)
}
func TestBatteryQueriesReceiptsAndTransfer(t *testing.T) {
	s := testutil.Storage(t)
	o, other := uuid.New(), uuid.New()
	fs := fields()
	c := create(t, s, o, fs)
	raw := []byte("Device,Date,Capacity\nPhone,2025-01-02,79.123456\nLaptop,2025-01-01,9\nTablet,2025-02-01,100\n")
	in := store.Import{RequestID: uuid.NewString(), SchemaRevision: 1, FileDigest: transfer.FileDigest(raw), Format: "csv"}
	first, e := s.Import(t.Context(), o, c.ID, in, raw)
	must(t, first, e)
	second, e := s.Import(t.Context(), o, c.ID, in, raw)
	must(t, second, e)
	if first.Count != 3 || model.Digest(first) != model.Digest(second) {
		t.Fatal(first, second)
	}
	in.Format = "json"
	if _, e = s.Import(t.Context(), o, c.ID, in, raw); !errors.Is(e, model.ErrConflict) {
		t.Fatal("receipt reuse", e)
	}
	q := store.QueryRequest{SchemaRevision: 1, Query: store.Query{Filters: []store.Filter{{Field: fs[2].ID, Op: "lt", Value: "80"}}, Sort: store.Sort{Field: fs[1].ID}}}
	p, e := s.Query(t.Context(), o, c.ID, q)
	must(t, p, e)
	if len(p.Records) != 2 || p.Records[0].Values[fs[0].ID] != "Laptop" {
		t.Fatal(p)
	}
	v, e := s.SaveView(t.Context(), o, c.ID, "", store.ViewWrite{Name: "Below 80%", SchemaRevision: 1, Query: q.Query}, false)
	must(t, v, e)
	q.Query.Sort = store.Sort{Field: fs[2].ID}
	p, e = s.Query(t.Context(), o, c.ID, q)
	must(t, p, e)
	if p.Records[0].Values[fs[2].ID] != "9" {
		t.Fatal("lexical numeric ordering", p)
	}
	q.Query.Search = "%"
	p, e = s.Query(t.Context(), o, c.ID, q)
	must(t, p, e)
	if len(p.Records) != 0 {
		t.Fatal("wildcard search")
	}
	q.Query.Search = ""
	var exported bytes.Buffer
	if e = s.Export(t.Context(), o, c.ID, q, "json", &exported); e != nil {
		t.Fatal(e)
	}
	var env transfer.Envelope
	if e = model.Decode(exported.Bytes(), &env); e != nil || len(env.Records) != 2 {
		t.Fatal(exported.String(), e)
	}
	imported, pv, e := transfer.Parse(exported.Bytes(), "json", fs, nil)
	must(t, pv, e)
	if !pv.Valid || len(imported) != 2 {
		t.Fatal(pv)
	}
	for _, operation := range []func() error{
		func() error { _, e := s.Collection(t.Context(), other, c.ID); return e }, func() error { _, e := s.Record(t.Context(), other, c.ID, first.IDs[0]); return e }, func() error { _, e := s.Query(t.Context(), other, c.ID, q); return e }, func() error { return s.Export(t.Context(), other, c.ID, q, "json", &bytes.Buffer{}) },
	} {
		if e = operation(); !errors.Is(e, sql.ErrNoRows) {
			t.Fatal("foreign access", e)
		}
	}
	// The deferred current schema FK and full membership keys reject cross-owner data.
	_, e = s.DB().ExecContext(t.Context(), `INSERT INTO records(owner,collection_id,id,schema_revision,data,logical_bytes) VALUES($1,$2,$3,1,'{}',2)`, other, c.ID, uuid.New())
	if e == nil {
		t.Fatal("cross-owner FK accepted")
	}
}
func TestSchemaPreviewBackfillAndRollback(t *testing.T) {
	s := testutil.Storage(t)
	o := uuid.New()
	fs := fields()
	c := create(t, s, o, fs)
	r := write(t, s, o, c, model.Values{fs[0].ID: "Phone", fs[2].ID: "79"})
	c = current(t, s, o, c.ID)
	changed := append([]model.Field{}, fs...)
	changed[0].Label = "Device name"
	changed = append(changed, model.Field{ID: uuid.NewString(), Label: "Healthy", Type: "boolean", Required: true})
	in := store.SchemaChange{Revisions: rev(c), Fields: changed, Backfill: model.Values{changed[3].ID: true}}
	p, e := s.PreviewSchema(t.Context(), o, c.ID, in)
	must(t, p, e)
	if p.AffectedRows != 1 || p.BackfilledValues != 1 {
		t.Fatal(p)
	}
	in.PreviewDigest = p.Digest
	in.AffectedCount = p.AffectedRows
	// An injected write failure must roll back schema publication, quota, record and view revisions.
	_, e = s.DB().ExecContext(t.Context(), `CREATE FUNCTION refuse_backfill() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'fixture failure'; END $$; CREATE TRIGGER reject_update BEFORE UPDATE ON records FOR EACH ROW EXECUTE FUNCTION refuse_backfill()`)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ApplySchema(t.Context(), o, c.ID, in); e == nil {
		t.Fatal("injected failure accepted")
	}
	after := current(t, s, o, c.ID)
	if after.SchemaRevision != 1 || after.DataRevision != c.DataRevision {
		t.Fatal("partial schema commit", after)
	}
	_, e = s.DB().ExecContext(t.Context(), `DROP TRIGGER reject_update ON records; DROP FUNCTION refuse_backfill()`)
	if e != nil {
		t.Fatal(e)
	}
	c, e = s.ApplySchema(t.Context(), o, c.ID, in)
	must(t, c, e)
	r, e = s.Record(t.Context(), o, c.ID, r.ID)
	must(t, r, e)
	if r.Values[changed[3].ID] != true || r.Revision != 2 {
		t.Fatal(r)
	}
	// A record mutation invalidates a reviewed destructive change.
	in = store.SchemaChange{Revisions: rev(c), Fields: changed[:2]}
	p, e = s.PreviewSchema(t.Context(), o, c.ID, in)
	must(t, p, e)
	in.PreviewDigest = p.Digest
	in.AffectedCount = p.AffectedRows
	in.Confirm = true
	write(t, s, o, c, model.Values{changed[0].ID: "Laptop", changed[3].ID: false})
	if _, e = s.ApplySchema(t.Context(), o, c.ID, in); !errors.Is(e, model.ErrConflict) {
		t.Fatal("stale destructive preview", e)
	}
	c = current(t, s, o, c.ID)
	in.Revisions = rev(c)
	p, e = s.PreviewSchema(t.Context(), o, c.ID, in)
	must(t, p, e)
	in.PreviewDigest = p.Digest
	in.AffectedCount = p.AffectedRows
	in.Confirm = false
	if _, e = s.ApplySchema(t.Context(), o, c.ID, in); !errors.Is(e, model.ErrInvalid) {
		t.Fatal("unconfirmed removal", e)
	}
	in.Confirm = true
	c, e = s.ApplySchema(t.Context(), o, c.ID, in)
	must(t, c, e)
	r, e = s.Record(t.Context(), o, c.ID, r.ID)
	must(t, r, e)
	if len(r.Values) != 1 {
		t.Fatal("removed data retained", r)
	}
}
func TestViewsAndChoiceDependencies(t *testing.T) {
	s := testutil.Storage(t)
	o := uuid.New()
	fs := fields()
	choice := model.Choice{ID: uuid.NewString(), Label: "Good"}
	fs = append(fs, model.Field{ID: uuid.NewString(), Label: "Health", Type: "enum", Choices: []model.Choice{choice, {ID: uuid.NewString(), Label: "Bad"}}})
	c := create(t, s, o, fs)
	write(t, s, o, c, model.Values{fs[0].ID: "Phone", fs[3].ID: choice.ID})
	v, e := s.SaveView(t.Context(), o, c.ID, "", store.ViewWrite{Name: "Capacity", SchemaRevision: 1, Query: store.Query{Columns: []string{fs[2].ID}}}, false)
	must(t, v, e)
	c = current(t, s, o, c.ID)
	in := store.SchemaChange{Revisions: rev(c), Fields: append([]model.Field{}, fs[:2]...)}
	in.Fields = append(in.Fields, fs[3])
	p, e := s.PreviewSchema(t.Context(), o, c.ID, in)
	must(t, p, e)
	if len(p.BrokenViews) != 1 || p.BrokenViews[0] != v.ID {
		t.Fatal(p)
	}
	in.PreviewDigest = p.Digest
	in.AffectedCount = p.AffectedRows
	if _, e = s.ApplySchema(t.Context(), o, c.ID, in); !errors.Is(e, model.ErrInvalid) {
		t.Fatal(e)
	}
	fs[3].Choices = fs[3].Choices[1:]
	in.Fields = fs
	if _, e = s.PreviewSchema(t.Context(), o, c.ID, in); e == nil {
		t.Fatal("in-use enum removal accepted")
	}
}
func TestConcurrentWritesImportsAndDeletion(t *testing.T) {
	s := testutil.Storage(t)
	replica := testutil.Replica(t, s)
	o := uuid.New()
	fs := fields()
	c := create(t, s, o, fs)
	r := write(t, s, o, c, model.Values{fs[0].ID: "A"})
	in := store.Write{SchemaRevision: 1, Revision: 1, Values: model.Values{fs[0].ID: "B"}}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, instance := range []*store.Store{s, replica} {
		wg.Go(func() { _, e := instance.Write(t.Context(), o, c.ID, r.ID, in, false); results <- e })
	}
	wg.Wait()
	close(results)
	success, conflicts := 0, 0
	for e := range results {
		if e == nil {
			success++
		} else if errors.Is(e, model.ErrConflict) {
			conflicts++
		} else {
			t.Fatal(e)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatal(success, conflicts)
	}
	raw := []byte("Device\nPhone\n")
	imp := store.Import{RequestID: uuid.NewString(), SchemaRevision: 1, Format: "csv", FileDigest: transfer.FileDigest(raw)}
	results = make(chan error, 2)
	for _, instance := range []*store.Store{s, replica} {
		wg.Go(func() { _, e := instance.Import(t.Context(), o, c.ID, imp, raw); results <- e })
	}
	wg.Wait()
	close(results)
	for e := range results {
		if e != nil {
			t.Fatal(e)
		}
	}
	c = current(t, s, o, c.ID)
	if c.RowCount != 2 {
		t.Fatal("duplicate import", c)
	}
	// Delete and edit both lock usage/collection first; the only outcomes are a stale delete
	// or deletion followed by 404. No orphan records or quota drift can survive.
	c = current(t, s, o, c.ID)
	r, e := s.Record(t.Context(), o, c.ID, r.ID)
	must(t, r, e)
	results = make(chan error, 2)
	wg.Go(func() {
		_, e := s.ChangeCollection(t.Context(), o, c.ID, store.Revisions{Revision: c.Revision, SchemaRevision: c.SchemaRevision, DataRevision: c.DataRevision, Confirm: true}, "", true)
		results <- e
	})
	wg.Go(func() {
		_, e := replica.Write(t.Context(), o, c.ID, r.ID, store.Write{SchemaRevision: 1, Revision: r.Revision, Values: model.Values{fs[0].ID: "C"}}, false)
		results <- e
	})
	wg.Wait()
	close(results)
	for e := range results {
		if e != nil && !errors.Is(e, model.ErrConflict) && !errors.Is(e, sql.ErrNoRows) {
			t.Fatal(e)
		}
	}
	var usage, actual int64
	if e = s.DB().QueryRowContext(t.Context(), `SELECT logical_bytes FROM owner_usage WHERE owner=$1`, o).Scan(&usage); e != nil {
		t.Fatal(e)
	}
	if e = s.DB().QueryRowContext(t.Context(), `SELECT COALESCE(sum(logical_bytes),0) FROM records WHERE owner=$1`, o).Scan(&actual); e != nil || usage != actual {
		t.Fatal(usage, actual, e)
	}
}
func TestPaginationNumericNullsAndCursorScope(t *testing.T) {
	s := testutil.Storage(t)
	o := uuid.New()
	fs := fields()
	c := create(t, s, o, fs)
	for i := 0; i < 115; i++ {
		v := model.Values{fs[0].ID: fmt.Sprint(i)}
		if i < 85 {
			v[fs[2].ID] = fmt.Sprint(i / 2)
		}
		write(t, s, o, c, v)
	}
	for _, desc := range []bool{false, true} {
		q := store.QueryRequest{SchemaRevision: 1, Query: store.Query{Columns: []string{fs[0].ID}, Sort: store.Sort{Field: fs[2].ID, Desc: desc}}}
		seen := map[string]bool{}
		last := ""
		for {
			p, e := s.Query(t.Context(), o, c.ID, q)
			must(t, p, e)
			for _, r := range p.Records {
				if seen[r.ID] {
					t.Fatal("duplicate page row")
				}
				seen[r.ID] = true
				if _, ok := r.Values[fs[2].ID]; ok {
					t.Fatal("projection leaked hidden value")
				}
			}
			if p.Next == "" {
				break
			}
			last = p.Next
			q.Cursor = p.Next
		}
		if len(seen) != 115 {
			t.Fatal("missing page rows", len(seen))
		}
		q.Cursor = last
		q.Query.Search = "other"
		if _, e := s.Query(t.Context(), o, c.ID, q); e == nil {
			t.Fatal("unbound cursor accepted")
		}
	}
}
func TestAtomicInvalidImportQuotaAndRetryAfterDeletion(t *testing.T) {
	s := testutil.Storage(t)
	o := uuid.New()
	fs := fields()
	c := create(t, s, o, fs)
	raw := []byte("Device,Capacity\nPhone,79\nLaptop,broken\n")
	in := store.Import{RequestID: uuid.NewString(), SchemaRevision: 1, Format: "csv", FileDigest: transfer.FileDigest(raw)}
	if _, e := s.Import(t.Context(), o, c.ID, in, raw); e == nil {
		t.Fatal("invalid import")
	}
	if current(t, s, o, c.ID).RowCount != 0 {
		t.Fatal("partial import")
	}
	_, e := s.DB().ExecContext(t.Context(), `UPDATE owner_usage SET logical_bytes=$2 WHERE owner=$1`, o, model.MaxOwnerBytes)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Write(t.Context(), o, c.ID, "", store.Write{RequestID: uuid.NewString(), SchemaRevision: 1, Values: model.Values{fs[0].ID: "x"}}, false); !errors.Is(e, model.ErrLimit) {
		t.Fatal("quota", e)
	}
	// A create receipt survives deleting its result; retry returns the original ID.
	inCreate := store.Create{RequestID: uuid.NewString(), Name: "Retry", Fields: fs}
	retry, e := s.Create(t.Context(), o, inCreate)
	must(t, retry, e)
	r := rev(retry)
	r.Confirm = true
	_, e = s.ChangeCollection(t.Context(), o, retry.ID, r, "", true)
	if e != nil {
		t.Fatal(e)
	}
	again, e := s.Create(t.Context(), o, inCreate)
	must(t, again, e)
	if again.ID != retry.ID {
		t.Fatal("recreated deleted result")
	}
	if _, e = s.Collection(t.Context(), o, retry.ID); !errors.Is(e, sql.ErrNoRows) {
		t.Fatal(e)
	}
}
func TestCapScanPlans(t *testing.T) {
	s := testutil.Storage(t)
	o := uuid.New()
	fs := fields()
	c := create(t, s, o, fs)
	// Representative cap-size data built in one isolated transaction, with true numeric JSON strings.
	_, e := s.DB().ExecContext(t.Context(), `INSERT INTO records(owner,collection_id,id,schema_revision,data,logical_bytes) SELECT $1,$2,md5(i::text)::uuid,1,jsonb_build_object($3::text,'Device '||i,$4::text,(i%100)::text),100 FROM generate_series(1,10000) i`, o, c.ID, fs[0].ID, fs[2].ID)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB().ExecContext(t.Context(), `UPDATE collections SET row_count=10000 WHERE owner=$1 AND id=$2`, o, c.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB().ExecContext(t.Context(), `UPDATE owner_usage SET logical_bytes=1000000 WHERE owner=$1`, o); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Write(t.Context(), o, c.ID, "", store.Write{RequestID: uuid.NewString(), SchemaRevision: 1, Values: model.Values{fs[0].ID: "Over cap"}}, false); !errors.Is(e, model.ErrLimit) {
		t.Fatal("row cap not enforced", e)
	}
	if _, e = s.DB().ExecContext(t.Context(), `ANALYZE records`); e != nil {
		t.Fatal(e)
	}
	start := time.Now()
	p, e := s.Query(t.Context(), o, c.ID, store.QueryRequest{SchemaRevision: 1, Query: store.Query{Filters: []store.Filter{{Field: fs[2].ID, Op: "lt", Value: "80"}}, Sort: store.Sort{Field: fs[2].ID}}})
	must(t, p, e)
	if len(p.Records) != 50 {
		t.Fatal(len(p.Records))
	}
	t.Logf("10,000 row typed range and sort: %s", time.Since(start))
	rows, e := s.DB().QueryContext(t.Context(), `EXPLAIN (ANALYZE,BUFFERS,FORMAT TEXT) SELECT id FROM records WHERE owner=$1 AND collection_id=$2 AND (data->>$3)::numeric<80 ORDER BY (data->>$3)::numeric,id LIMIT 51`, o, c.ID, fs[2].ID)
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	for rows.Next() {
		var line string
		if e = rows.Scan(&line); e != nil {
			t.Fatal(e)
		}
		t.Log(line)
	}
}

func TestSchemaApplyRacesRecordEdit(t *testing.T) {
	s := testutil.Storage(t)
	replica := testutil.Replica(t, s)
	o := uuid.New()
	fs := fields()
	c := create(t, s, o, fs)
	r := write(t, s, o, c, model.Values{fs[0].ID: "Phone"})
	c = current(t, s, o, c.ID)
	fs[0].Label = "Device name"
	in := store.SchemaChange{Revisions: rev(c), Fields: fs}
	p, e := s.PreviewSchema(t.Context(), o, c.ID, in)
	must(t, p, e)
	in.PreviewDigest = p.Digest
	in.AffectedCount = p.AffectedRows
	var wg sync.WaitGroup
	results := make(chan error, 2)
	wg.Go(func() { _, e := s.ApplySchema(t.Context(), o, c.ID, in); results <- e })
	wg.Go(func() {
		_, e := replica.Write(t.Context(), o, c.ID, r.ID, store.Write{SchemaRevision: 1, Revision: 1, Values: model.Values{fs[0].ID: "Laptop"}}, false)
		results <- e
	})
	wg.Wait()
	close(results)
	success, conflicts := 0, 0
	for e := range results {
		if e == nil {
			success++
		} else if errors.Is(e, model.ErrConflict) {
			conflicts++
		} else {
			t.Fatal(e)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatal(success, conflicts)
	}
}
func TestOwnerQuotaSerializesAcrossCollections(t *testing.T) {
	s := testutil.Storage(t)
	replica := testutil.Replica(t, s)
	o := uuid.New()
	fs := fields()
	one, two := create(t, s, o, fs), create(t, s, o, fs)
	values := model.Values{fs[0].ID: "Phone"}
	raw, _ := json.Marshal(values)
	if _, e := s.DB().ExecContext(t.Context(), `UPDATE owner_usage SET logical_bytes=$2 WHERE owner=$1`, o, model.MaxOwnerBytes-len(raw)); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i, c := range []store.Collection{one, two} {
		instance := []*store.Store{s, replica}[i]
		wg.Go(func() {
			_, e := instance.Write(t.Context(), o, c.ID, "", store.Write{RequestID: uuid.NewString(), SchemaRevision: 1, Values: model.Values{fs[0].ID: "Phone"}}, false)
			results <- e
		})
	}
	wg.Wait()
	close(results)
	success, limits := 0, 0
	for e := range results {
		if e == nil {
			success++
		} else if errors.Is(e, model.ErrLimit) {
			limits++
		} else {
			t.Fatal(e)
		}
	}
	if success != 1 || limits != 1 {
		t.Fatal(success, limits)
	}
}

func TestCreateFromFile(t *testing.T) {
	s, o, ctx := testutil.Storage(t), uuid.New(), t.Context()
	raw := []byte("Amount\n12.30\n42.50\n")
	in := store.CreateImport{RequestID: uuid.NewString(), Name: "Costs", Format: "csv", FileDigest: transfer.FileDigest(raw)}
	if _, e := s.CreateFromFile(ctx, o, in, []byte("changed")); !errors.Is(e, model.ErrConflict) {
		t.Fatal(e)
	}
	c, e := s.CreateFromFile(ctx, o, in, raw)
	if e != nil || c.RowCount != 2 || c.DataRevision != 3 || c.Fields[0].Type != "number" {
		t.Fatal(c, e)
	}
	again, e := s.CreateFromFile(ctx, o, in, raw)
	if e != nil || again.ID != c.ID || again.Fields[0].ID != c.Fields[0].ID {
		t.Fatal(again, e)
	}
	in.Name = "Other"
	if _, e := s.CreateFromFile(ctx, o, in, raw); !errors.Is(e, model.ErrConflict) {
		t.Fatal(e)
	}
	// Only the first record fits. Both it and the new schema must roll back.
	in.RequestID = uuid.NewString()
	if _, e = s.DB().ExecContext(ctx, "UPDATE owner_usage SET logical_bytes=$2 WHERE owner=$1", o, model.MaxOwnerBytes-60); e != nil {
		t.Fatal(e)
	}
	if _, e = s.CreateFromFile(ctx, o, in, raw); !errors.Is(e, model.ErrLimit) {
		t.Fatal(e)
	}
	list, e := s.Collections(ctx, o)
	if e != nil || len(list) != 1 || list[0].RowCount != 2 {
		t.Fatal(list, e)
	}
}

func TestImportBatchesRollbackAndRetry(t *testing.T) {
	s, owner, ctx := testutil.Storage(t), uuid.New(), t.Context()
	prefix := append([]byte("Amount\n"), bytes.Repeat([]byte("42\n"), 10)...)
	raw := append(bytes.Clone(prefix), bytes.Repeat([]byte("43\n"), 999)...)
	create := store.CreateImport{RequestID: uuid.NewString(), Name: "Costs", Format: "csv", PreviewBytes: int64(len(prefix)), FileDigest: transfer.FileDigest(prefix)}
	c, err := s.CreateFromFile(ctx, owner, create, raw)
	if err != nil || c.RowCount != 1009 {
		t.Fatal(c, err)
	}
	in := store.Import{RequestID: uuid.NewString(), SchemaRevision: 1, Format: "csv", PreviewBytes: create.PreviewBytes, FileDigest: create.FileDigest}
	_, err = s.Import(ctx, owner, c.ID, in, append(bytes.Clone(raw), []byte("oops\n")...))
	var p *transfer.Preview
	if !errors.As(err, &p) || p.Errors[0].Row != 1010 {
		t.Fatal(err)
	}
	after, err := s.Collection(ctx, owner, c.ID)
	if err != nil || after.RowCount != c.RowCount || after.DataRevision != c.DataRevision {
		t.Fatal(after, err)
	}
	result, err := s.Import(ctx, owner, c.ID, in, raw)
	if err != nil || result.Count != 1009 {
		t.Fatal(result.Count, err)
	}
	retry, err := s.Import(ctx, owner, c.ID, in, raw)
	if err != nil || retry.IDs[0] != result.IDs[0] {
		t.Fatal(err)
	}
	raw[len(raw)-2] = '4'
	if _, err = s.Import(ctx, owner, c.ID, in, raw); !errors.Is(err, model.ErrConflict) {
		t.Fatal(err)
	}
}
