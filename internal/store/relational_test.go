package store_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/razzie-cloud/collections/internal/db"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/store"
	"github.com/razzie-cloud/collections/internal/testutil"
	"github.com/razzie-cloud/collections/internal/transfer"
	"os"
	"testing"
)

func TestRelationalViews(t *testing.T) {
	s := testutil.Storage(t)
	o := uuid.New()
	fs := fields()
	a := create(t, s, o, fs)
	bs := fields()
	b := create(t, s, o, bs)
	for i := 0; i < 60; i++ {
		write(t, s, o, a, model.Values{fs[0].ID: "match", fs[2].ID: "9"})
	}
	write(t, s, o, a, model.Values{fs[0].ID: "unmatched"})
	write(t, s, o, b, model.Values{bs[0].ID: "match", bs[2].ID: "9.0"})
	ref := func(c store.Collection, id string) string { return c.ID + "." + id }
	d := store.Definition{Primary: a.ID, Joins: []store.Join{{Type: "left", Collection: b.ID, Left: ref(a, fs[2].ID), Right: ref(b, bs[2].ID)}}, Columns: []store.ViewColumn{{Field: ref(b, bs[0].ID), Label: "Customer"}, {Field: ref(a, fs[0].ID), Label: "Order"}}, Query: store.Query{Sort: store.Sort{Field: ref(a, fs[0].ID)}}}
	in := store.ViewInput{Name: "Orders", Definition: d, Schemas: map[string]int64{a.ID: 1, b.ID: 1}}
	v, e := s.WriteRelational(t.Context(), o, "", in, false)
	must(t, v, e)
	limits := store.DefaultLimits()
	limits.MaxJoins = 0
	reduced := store.New(s.DB(), limits)
	if _, err := reduced.WriteRelational(t.Context(), o, "", in, false); !errors.Is(err, model.ErrLimit) {
		t.Fatal(err)
	}
	if _, err := reduced.QueryRelational(t.Context(), o, in, ""); !errors.Is(err, model.ErrLimit) {
		t.Fatal(err)
	}
	saved := in
	saved.ViewID = v.ID
	if _, err := reduced.QueryRelational(t.Context(), o, saved, ""); err != nil {
		t.Fatal(err)
	}
	p, e := s.QueryRelational(t.Context(), o, in, "")
	must(t, p, e)
	if len(p.Records) != 50 || p.Next == "" || p.Fields[0].Label != "Customer" {
		t.Fatal(p)
	}
	p2, e := s.QueryRelational(t.Context(), o, in, p.Next)
	must(t, p2, e)
	if len(p2.Records) != 11 {
		t.Fatal(p2)
	}
	seen := map[string]bool{}
	for _, r := range append(p.Records, p2.Records...) {
		if seen[r.ID] {
			t.Fatal("duplicate")
		}
		seen[r.ID] = true
	}
	d.Joins[0].Type = "inner"
	in.Definition = d
	p, e = s.QueryRelational(t.Context(), o, in, "")
	must(t, p, e)
	if len(p.Records) != 50 {
		t.Fatal(p)
	}
	if _, e = s.QueryRelational(t.Context(), uuid.New(), in, ""); e == nil {
		t.Fatal("foreign owner")
	}
	var buf bytes.Buffer
	must(t, 0, s.ExportRelational(t.Context(), o, in, "json", &buf))
	if !bytes.Contains(buf.Bytes(), []byte("Customer")) {
		t.Fatal(buf.String())
	}
	imported, importPreview, err := transfer.Infer(buf.Bytes(), "json")
	must(t, imported, err)
	if !importPreview.Valid || len(importPreview.Fields) != 2 {
		t.Fatal(importPreview)
	}

	for _, c := range []store.Collection{a, b} {
		c = current(t, s, o, c.ID)
		r := rev(c)
		r.Confirm = true
		var dep *store.DependencyError
		if _, e = s.ChangeCollection(t.Context(), o, c.ID, r, "", true); !errors.As(e, &dep) {
			t.Fatal("deletion", e)
		}
	}
	c := current(t, s, o, b.ID)
	change := store.SchemaChange{Revisions: rev(c), Fields: bs[:2]}
	preview, e := s.PreviewSchema(t.Context(), o, b.ID, change)
	must(t, preview, e)
	if len(preview.BrokenViews) != 1 {
		t.Fatal("schema dependency", preview)
	}
	// A compatible rename advances the view revision; stale saves are rejected.
	bs[0].Label = "Renamed"
	change.Fields = bs
	preview, e = s.PreviewSchema(t.Context(), o, b.ID, change)
	must(t, preview, e)
	change.PreviewDigest = preview.Digest
	change.AffectedCount = preview.AffectedRows
	_, e = s.ApplySchema(t.Context(), o, b.ID, change)
	must(t, 0, e)
	in.Revision = v.Revision
	in.Schemas[b.ID] = 2
	if _, e = s.WriteRelational(t.Context(), o, v.ID, in, false); !errors.Is(e, model.ErrConflict) {
		t.Fatal("stale revision", e)
	}
	v, e = s.RelationalView(t.Context(), o, v.ID)
	must(t, v, e)
	in.Revision = v.Revision
	_, e = s.WriteRelational(t.Context(), o, v.ID, in, true)
	must(t, 0, e)
}

func TestRelationalFanoutAndDeletionRace(t *testing.T) {
	s := testutil.Storage(t)
	o := uuid.New()
	fs := fields()
	a := create(t, s, o, fs)
	bs := fields()
	b := create(t, s, o, bs)
	for _, c := range []store.Collection{a, b} {
		f := c.Fields[0]
		_, e := s.DB().ExecContext(t.Context(), `INSERT INTO records(owner,collection_id,id,schema_revision,data,logical_bytes) SELECT $1,$2,md5(i::text)::uuid,1,jsonb_build_object($3::text,'same'),50 FROM generate_series(1,101) i`, o, c.ID, f.ID)
		must(t, 0, e)
	}
	d := store.Definition{Primary: a.ID, Joins: []store.Join{{Type: "inner", Collection: b.ID, Left: a.ID + "." + fs[0].ID, Right: b.ID + "." + bs[0].ID}}, Columns: []store.ViewColumn{{Field: a.ID + "." + fs[0].ID, Label: "Name"}}}
	in := store.ViewInput{Name: "Fanout", Definition: d, Schemas: map[string]int64{a.ID: 1, b.ID: 1}}
	if _, e := s.QueryRelational(t.Context(), o, in, ""); !errors.Is(e, model.ErrLimit) {
		t.Fatal("fanout", e)
	}
	in.Definition.Query.Search = "absent"
	if _, e := s.QueryRelational(t.Context(), o, in, ""); !errors.Is(e, model.ErrLimit) {
		t.Fatal("filtered fanout", e)
	}
	in.Definition.Query.Search = ""
	// Removing a source and creating a dependent view serialize on the same owner.
	for i := 0; i < 5; i++ {
		c := create(t, s, o, fields())
		d := store.Definition{Primary: c.ID, Columns: []store.ViewColumn{{Field: c.ID + "." + c.Fields[0].ID, Label: "Name"}}}
		var viewErr, deleteErr error
		var created store.RelationalView
		start := make(chan struct{})
		done := make(chan struct{})
		go func() {
			<-start
			created, viewErr = s.WriteRelational(t.Context(), o, "", store.ViewInput{Name: "Race", Definition: d, Schemas: map[string]int64{c.ID: 1}}, false)
			close(done)
		}()
		close(start)
		r := rev(c)
		r.Confirm = true
		_, deleteErr = s.ChangeCollection(t.Context(), o, c.ID, r, "", true)
		<-done
		if viewErr == nil && deleteErr == nil {
			t.Fatal("both operations committed")
		}
		if viewErr == nil {
			if _, e := s.RelationalView(t.Context(), o, created.ID); e != nil {
				t.Fatal(e)
			}
		}
	}
}

func TestRelationalLegacyMigration(t *testing.T) {
	s := testutil.Storage(t)
	o := uuid.New()
	fs := fields()
	c := create(t, s, o, fs)
	write(t, s, o, c, model.Values{fs[0].ID: "Preserved"})
	provider, e := goose.NewProvider(goose.DialectPostgres, s.DB(), os.DirFS("../db/migrations"))
	must(t, provider, e)
	_, e = provider.DownTo(t.Context(), 1)
	must(t, 0, e)
	id := uuid.NewString()
	raw, _ := json.Marshal(store.Query{Columns: []string{fs[0].ID}})
	_, e = s.DB().ExecContext(t.Context(), `INSERT INTO views(owner,collection_id,id,name,schema_revision,definition) VALUES($1,$2,$3,'Existing view',1,$4)`, o, c.ID, id, raw)
	must(t, 0, e)
	must(t, 0, db.Migrate(t.Context(), s.DB()))
	v, e := s.RelationalView(t.Context(), o, id)
	must(t, v, e)
	p, e := s.QueryRelational(t.Context(), o, store.ViewInput{Definition: v.Definition, Schemas: v.Schemas}, "")
	must(t, p, e)
	if v.Name != "Existing view" || len(p.Records) != 1 || p.Records[0].Values[c.ID+"."+fs[0].ID] != "Preserved" {
		t.Fatal(v, p)
	}
	c = current(t, s, o, c.ID)
	r := rev(c)
	r.Confirm = true
	var dep *store.DependencyError
	if _, e = s.ChangeCollection(t.Context(), o, c.ID, r, "", true); !errors.As(e, &dep) {
		t.Fatal(e)
	}
}

func TestRaisedJoinLimit(t *testing.T) {
	s := testutil.Storage(t)
	owner := uuid.New()
	a := create(t, s, owner, fields())
	left := a.ID + "." + a.Fields[0].ID
	in := store.ViewInput{Name: "Extended", Schemas: map[string]int64{a.ID: 1}, Definition: store.Definition{Primary: a.ID, Columns: []store.ViewColumn{{Field: left, Label: "Primary"}}}}
	for range 4 {
		b := create(t, s, owner, fields())
		in.Schemas[b.ID] = 1
		in.Definition.Joins = append(in.Definition.Joins, store.Join{Type: "left", Collection: b.ID, Left: left, Right: b.ID + "." + b.Fields[0].ID})
	}
	if _, err := s.WriteRelational(t.Context(), owner, "", in, false); !errors.Is(err, model.ErrLimit) {
		t.Fatal(err)
	}
	limits := store.DefaultLimits()
	limits.MaxJoins = 4
	v, err := store.New(s.DB(), limits).WriteRelational(t.Context(), owner, "", in, false)
	must(t, v, err)
	in.ViewID = v.ID
	in.Revision = v.Revision
	if _, err = s.QueryRelational(t.Context(), owner, in, ""); err != nil {
		t.Fatal(err)
	}
	in.Definition.Joins[0].Type = "inner"
	if _, err = s.WriteRelational(t.Context(), owner, v.ID, in, false); !errors.Is(err, model.ErrLimit) {
		t.Fatal(err)
	}
}
