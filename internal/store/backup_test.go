package store_test

import (
	"bytes"
	"context"
	"database/sql"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/db"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/store"
	"github.com/razzie-cloud/collections/internal/testutil"
)

// Optional acceptance check: restore a whole disposable database into a second
// freshly created database. Never restore over any existing database or schema.
func TestWholeDatabaseBackupRestore(t *testing.T) {
	container := os.Getenv("TEST_POSTGRES_CONTAINER")
	if container == "" {
		t.Skip("set TEST_POSTGRES_CONTAINER for the disposable loopback database")
	}
	if !regexp.MustCompile(`^collections-verification-[a-z-]+$`).MatchString(container) {
		t.Fatal("use an explicitly named Collections verification container")
	}
	fixture := testutil.Storage(t) // validates the explicitly disposable loopback endpoint
	u, e := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	sourceName := "collections_backup_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, e = fixture.DB().ExecContext(t.Context(), "CREATE DATABASE "+sourceName); e != nil {
		t.Fatal(e)
	}
	defer fixture.DB().ExecContext(context.Background(), "DROP DATABASE "+sourceName+" WITH (FORCE)")
	u.Path = "/" + sourceName
	u.RawQuery = "sslmode=disable"
	source, e := sql.Open("pgx", u.String())
	if e != nil {
		t.Fatal(e)
	}
	defer source.Close()
	if e = db.Migrate(t.Context(), source); e != nil {
		t.Fatal(e)
	}
	s := store.New(source, store.DefaultLimits())
	owner := uuid.New()
	fs := fields()
	c := create(t, s, owner, fs)
	r := write(t, s, owner, c, model.Values{fs[0].ID: "Backup phone", fs[2].ID: "79.123456"})
	_, e = s.SaveView(t.Context(), owner, c.ID, "", store.ViewWrite{Name: "Below 80%", SchemaRevision: 1, Query: store.Query{Filters: []store.Filter{{Field: fs[2].ID, Op: "lt", Value: "80"}}}}, false)
	if e != nil {
		t.Fatal(e)
	}
	joined, e := s.WriteRelational(t.Context(), owner, "", store.ViewInput{
		Name:       "Independent",
		Definition: store.Definition{Primary: c.ID, Columns: []store.ViewColumn{{Field: c.ID + "." + fs[0].ID, Label: "Device"}}},
		Schemas:    map[string]int64{c.ID: 1},
	}, false)
	if e != nil {
		t.Fatal(e)
	}
	c = current(t, s, owner, c.ID)
	dump := exec.CommandContext(t.Context(), "docker", "--context", "default", "exec", container, "pg_dump", "-U", u.User.Username(), "-d", strings.TrimPrefix(u.Path, "/"), "--no-owner", "--no-acl")
	backup, e := dump.Output()
	if e != nil {
		t.Fatal(e)
	}
	admin, e := sql.Open("pgx", u.String())
	if e != nil {
		t.Fatal(e)
	}
	defer admin.Close()
	name := "collections_restore_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, e = admin.ExecContext(t.Context(), "CREATE DATABASE "+name); e != nil {
		t.Fatal(e)
	}
	defer admin.ExecContext(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
	restore := exec.CommandContext(t.Context(), "docker", "--context", "default", "exec", "-i", container, "psql", "-X", "-v", "ON_ERROR_STOP=1", "-U", u.User.Username(), "-d", name)
	restore.Stdin = bytes.NewReader(backup)
	if out, e := restore.CombinedOutput(); e != nil {
		t.Fatalf("restore: %v %s", e, out)
	}
	u.Path = "/" + name
	q := u.Query()
	q.Set("search_path", "public")
	u.RawQuery = q.Encode()
	database, e := sql.Open("pgx", u.String())
	if e != nil {
		t.Fatal(e)
	}
	defer database.Close()
	if e = db.Migrate(t.Context(), database); e != nil {
		t.Fatal(e)
	}
	restored := store.New(database, store.DefaultLimits())
	actual, e := restored.Collection(t.Context(), owner, c.ID)
	if e != nil || model.Digest(actual) != model.Digest(c) {
		t.Fatal("collection/views not restored", e)
	}
	actualView, e := restored.RelationalView(t.Context(), owner, joined.ID)
	if e != nil || model.Digest(actualView) != model.Digest(joined) {
		t.Fatal("independent view not restored", e)
	}
	c = actual
	revision := rev(c)
	revision.Confirm = true
	if _, e = restored.ChangeCollection(t.Context(), owner, c.ID, revision, "", true); e == nil {
		t.Fatal("restored dependencies did not protect collection")
	}
	again, e := restored.Record(t.Context(), owner, c.ID, r.ID)
	if e != nil || model.Digest(again) != model.Digest(r) {
		t.Fatal("record not restored", e)
	}
}
