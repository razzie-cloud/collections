// Package testutil creates isolated schemas in an explicitly disposable loopback database.
package testutil

import (
	"context"
	"database/sql"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/razzie-cloud/collections/internal/db"
	"github.com/razzie-cloud/collections/internal/store"
	"net/url"
	"os"
	"strings"
	"testing"
)

func Storage(t *testing.T) *store.Store {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("set disposable loopback TEST_DATABASE_URL")
	}
	u, e := url.Parse(raw)
	if e != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") {
		t.Fatal("integration database must be loopback")
	}
	admin, e := sql.Open("pgx", raw)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { admin.Close() })
	schema := "collections_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, e = admin.ExecContext(t.Context(), "CREATE SCHEMA "+schema); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _, _ = admin.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	database, e := sql.Open("pgx", u.String())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { database.Close() })
	database.SetMaxOpenConns(4)
	if e = db.Migrate(t.Context(), database); e != nil {
		t.Fatal(e)
	}
	return store.New(database, store.DefaultLimits())
}

// Replica opens an independent pool against the same isolated schema.
func Replica(t *testing.T, first *store.Store) *store.Store {
	t.Helper()
	u, e := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	var schema string
	if e = first.DB().QueryRowContext(t.Context(), `SELECT current_schema()`).Scan(&schema); e != nil {
		t.Fatal(e)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	database, e := sql.Open("pgx", u.String())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { database.Close() })
	database.SetMaxOpenConns(4)
	return store.New(database, store.DefaultLimits())
}
