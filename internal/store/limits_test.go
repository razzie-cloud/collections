package store_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/store"
	"github.com/razzie-cloud/collections/internal/testutil"
	"github.com/razzie-cloud/collections/internal/transfer"
)

func TestConfiguredCollectionAndRowLimits(t *testing.T) {
	base := testutil.Storage(t)
	limits := store.DefaultLimits()
	limits.MaxRows = 2
	limits.MaxCollections = 1
	s := store.New(base.DB(), limits)
	owner := uuid.New()
	fs := fields()
	c := create(t, s, owner, fs)
	if _, err := s.Create(t.Context(), owner, store.Create{RequestID: uuid.NewString(), Name: "Extra", Fields: fs}); !errors.Is(err, model.ErrLimit) {
		t.Fatal("collection limit", err)
	}
	create(t, s, uuid.New(), fs) // Each owner gets their own allowance.
	write(t, s, owner, c, model.Values{fs[0].ID: "First"})
	raw := []byte("Device\nSecond\nThird\n")
	in := store.Import{RequestID: uuid.NewString(), SchemaRevision: 1, Format: "csv", FileDigest: transfer.FileDigest(raw)}
	if _, err := s.Import(t.Context(), owner, c.ID, in, raw); !errors.Is(err, model.ErrLimit) {
		t.Fatal("import row limit", err)
	}
	if current(t, s, owner, c.ID).RowCount != 1 {
		t.Fatal("partial import")
	}
	write(t, s, owner, c, model.Values{fs[0].ID: "Second"})
	if _, err := s.Write(t.Context(), owner, c.ID, "", store.Write{RequestID: uuid.NewString(), SchemaRevision: 1, Values: model.Values{fs[0].ID: "Third"}}, false); !errors.Is(err, model.ErrLimit) {
		t.Fatal("manual row limit", err)
	}
	raw = []byte("Device\nOne\nTwo\nThree\n")
	if _, err := s.CreateFromFile(t.Context(), uuid.New(), store.CreateImport{RequestID: uuid.NewString(), Name: "Imported", Format: "csv", FileDigest: transfer.FileDigest(raw)}, raw); !errors.Is(err, model.ErrLimit) {
		t.Fatal("create from file row limit", err)
	}
	// A second store with larger limits can append without changing other stores.
	write(t, base, owner, c, model.Values{fs[0].ID: "Third"})
	if current(t, s, owner, c.ID).RowCount != 3 {
		t.Fatal("limits leaked between store instances")
	}
}

func TestConfiguredOwnerBytes(t *testing.T) {
	base := testutil.Storage(t)
	fs := fields()
	owner := uuid.New()
	values := model.Values{fs[0].ID: "First"}
	raw, _ := json.Marshal(values)
	limits := store.DefaultLimits()
	limits.MaxOwnerBytes = int64(len(raw))
	s := store.New(base.DB(), limits)
	c := create(t, s, owner, fs)
	r := write(t, s, owner, c, values) // Exact boundary is allowed.
	other := create(t, s, owner, fs)
	data := []byte("Device\nSecond\n")
	if _, err := s.Import(t.Context(), owner, other.ID, store.Import{RequestID: uuid.NewString(), SchemaRevision: 1, Format: "csv", FileDigest: transfer.FileDigest(data)}, data); !errors.Is(err, model.ErrLimit) {
		t.Fatal("owner import quota", err)
	}
	if _, err := s.Write(t.Context(), owner, c.ID, r.ID, store.Write{SchemaRevision: 1, Revision: r.Revision, Values: model.Values{fs[0].ID: "Larger value"}}, false); !errors.Is(err, model.ErrLimit) {
		t.Fatal("edit quota", err)
	}
	c = current(t, s, owner, c.ID)
	changed := append(append([]model.Field{}, fs...), model.Field{ID: uuid.NewString(), Label: "Added", Type: "boolean", Required: true})
	change := store.SchemaChange{Revisions: rev(c), Fields: changed, Backfill: model.Values{changed[3].ID: true}}
	preview, err := s.PreviewSchema(t.Context(), owner, c.ID, change)
	if err != nil {
		t.Fatal(err)
	}
	change.PreviewDigest = preview.Digest
	change.AffectedCount = preview.AffectedRows
	if _, err = s.ApplySchema(t.Context(), owner, c.ID, change); !errors.Is(err, model.ErrLimit) {
		t.Fatal("schema quota", err)
	}
	if current(t, s, owner, c.ID).SchemaRevision != 1 {
		t.Fatal("partial schema change")
	}
	// Lowering a quota keeps data and permits shrinking edits and deletion.
	limits.MaxOwnerBytes = 1
	s = store.New(base.DB(), limits)
	edited, err := s.Write(t.Context(), owner, c.ID, r.ID, store.Write{SchemaRevision: 1, Revision: r.Revision, Values: model.Values{fs[0].ID: "x"}}, false)
	if err != nil {
		t.Fatal("shrinking above quota", err)
	}
	if _, err = s.Write(t.Context(), owner, c.ID, r.ID, store.Write{SchemaRevision: 1, Revision: edited.Revision}, true); err != nil {
		t.Fatal("delete above quota", err)
	}
}

func TestRaisedRowLimitAndExport(t *testing.T) {
	base := testutil.Storage(t)
	limits := store.DefaultLimits()
	limits.MaxRows = model.MaxRows + 1
	s := store.New(base.DB(), limits)
	owner := uuid.New()
	fs := fields()
	c := create(t, s, owner, fs)
	if _, err := s.DB().ExecContext(t.Context(), `INSERT INTO records(owner,collection_id,id,schema_revision,data,logical_bytes) SELECT $1,$2,md5(i::text)::uuid,1,jsonb_build_object($3::text,'x'),45 FROM generate_series(1,10000) i`, owner, c.ID, fs[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(t.Context(), `UPDATE collections SET row_count=10000 WHERE owner=$1 AND id=$2`, owner, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(t.Context(), `UPDATE owner_usage SET logical_bytes=450000 WHERE owner=$1`, owner); err != nil {
		t.Fatal(err)
	}
	write(t, s, owner, c, model.Values{fs[0].ID: "Last"})
	var output bytes.Buffer
	if err := s.Export(t.Context(), owner, c.ID, store.QueryRequest{SchemaRevision: 1}, "csv", &output); err != nil {
		t.Fatal("raised export limit", err)
	}
	if strings.Count(output.String(), "\n") != limits.MaxRows+1 {
		t.Fatal("incomplete export")
	}
}
