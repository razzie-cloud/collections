# Collections

Private collections with typed fields, editable records, saved filtered tables,
and CSV/JSON transfer. Gateway owns sign-in. PostgreSQL owns all application data.

The first release includes schema preview/apply, required-value backfills,
revision conflicts, bounded imports and retry receipts. Relationships,
calculations, charts, sharing, external APIs and Files integration are deferred.

Run from this independent Go module:

```sh
go build ./...
go vet ./...
go test ./...
go test -race ./...
```

Persistence tests need a disposable loopback `TEST_DATABASE_URL`. Browser tests
also need `CHROMIUM_EXECUTABLE_PATH`. They use real handlers, signed assertions,
production CSP and temporary PostgreSQL schemas. `SCREENSHOT_DIR` optionally
keeps their screenshots. An optional whole-database restore check also needs
`TEST_POSTGRES_CONTAINER`; see [verification](docs/verification.md).

For a standalone launch, set `ORIGIN`, `ACCESS_GATEWAY_URL` and `POSTGRES_URI`
(or `POSTGRES_URI_FROM` with `BROKER_TOKEN_FILE`), then run
`go run ./cmd/collections`. All ordinary requests require signed Gateway identity.
Only bundled GET/HEAD assets are public; probes use a private host.
Optional `MAX_JOINS`, `MAX_ROWS`, `MAX_COLLECTIONS` and `MAX_OWNER_BYTES` configure the shared
per-view join limit, per-collection row cap, per-owner collection cap and per-owner logical byte quota.
Defaults are `3`, `10000`, `128` and `104857600`; missing/empty settings retain them.
See the [capacity settings](docs/reference.md#storage-and-writes) for validation
and the prefixed Compose/Swarm variable names.
Parent Compose provides Air and the scoped broker grant through `make local-up`.
The parent registers this repository as a Git submodule and initializes its pinned commit.

See the [service reference](docs/reference.md), [contributor guide](AGENTS.md)
and [verification record](docs/verification.md). Back up the entire database.

Independent views combine up to four collections with left or inner joins, custom
column order and headings. Referenced collections and fields are protected from
deletion. See [the reference](docs/reference.md#independent-views).
