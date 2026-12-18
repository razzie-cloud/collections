# Verification — 2026-12-16

The MVP is implemented locally. No remote, component commit, parent gitlink,
release or image publication was created. The new remote is unverified.
See the parent's `docs/collections-release.md` for the concrete publication handoff.

## Passed

- Go format, build and vet for Collections; full ordinary and race suites with a
  disposable PostgreSQL 17 container published only on loopback. Tests isolate
  schemas; replica races use independent connection pools against the same schema.
- Signed identity boundaries, private probes, spoofed identity, Origin/body bounds,
  English/Hungarian production HTML and HTMX fragments. Foreign valid IDs return
  404 for regular users and signed admins, including record writes and exports.
- Immutable schemas/composite ownership FKs, typed validation, duplicate/nested
  JSON keys, required/null/unknown values, decimal precision and JSON exponent
  expansion. Lossless JSON and exact structured JSON browser editing are covered.
- Identical create/import retries, changed-key conflicts, deleted create receipts,
  row/owner quotas, racing edits/deletion, racing schema apply/edit and concurrent
  owner quotas across collections. Injected backfill failure rolls back the new
  schema, changed values and revisions. View dependencies and in-use enum choices
  prevent incompatible edits. Stale destructive previews are rejected.
- Numeric/date filters and ordering, literal wildcard escaping, selected columns,
  missing/null pagination with ties and query-bound cursors. A 115-row fixture
  crosses multiple pages in both sort directions without duplication or omission.
- CSV empty/unset/null/escaped backslash and structured values, enum labels,
  malformed row locations, mapping, JSON envelope import and exact JSON transfer.
  Imports reject invalid rows atomically. Oversized files/row counts are bounded.
  Spreadsheet-safe CSV protects formula-like text and headers.
- Whole-database pg_dump/psql restore into a new disposable database, preserving
  collections, record values/revisions and views; Goose accepts the restored state.
  The source and restored databases are separately created and removed by the test.
- Headless Brave/Chromium production handlers/CSP in English/Hungarian, light/dark
  and 390/768/1440 widths. Geometry checks cover page/editor bounds, toolbar/control
  heights, shared query-control edges, the search button and account icon/text.
  Representative screenshots were visually inspected in all viewport categories.
- Browser entry from an empty collection through field creation and decimal record
  saving; CSV preview/append; below-80 filtering, typed sorting and saved views;
  schema rename preserving saved references; record conflict/draft/reload/save;
  keyboard row opening; stable header/sidebar swaps; direct loads and fresh native
  Back/Forward restoration. Canceled UI/history navigation retains an editor draft.
  Browser/CSP errors are checked throughout.
- Collections production distroless image (UID 10001) and Air development image
  builds on the verified local Docker daemon. Local builds used
  `razcloud-collections:validation` and `razcloud-collections:dev`.
- Parent `make test-localization`; local-up first-run/repeat/missing-component
  fixtures; real broker development-token generation/permissions/repeat fixtures;
  atomic image-tag-selection fixtures; Compose/default/storage-demo/legacy config.
- Landing build/vet/race tests with its new localized configured card. A temporary
  production-template fixture checked public/Home pages in both languages/themes
  at 390/768/1440, including card bounds, icon/text alignment and screenshots.
  Temporary fixture source was removed after acceptance.
- Infra helper suite, including fake-Docker token ownership, authenticated
  discovery, UID 10001 mounts and two-replica readiness. Shell syntax and rendered
  Swarm `make config` validation used `.env.example`, explicit validation image
  tags and the default local context. No operator environment was overwritten.
- Parent/Landing/infra whitespace checks. The independent app's source is
  intentionally untracked in the parent and remains in its own local repository.

## Cap measurement

The ordinary store suite inserts 10,000 representative records, collects table
statistics, tests write admission at the row cap and measures a numeric range plus
sort/page. On this workstation the final request took about 8.3 ms. PostgreSQL's
EXPLAIN ANALYZE used a sequential scan (8,000 matches/2,000 removed), a top-N
heapsort with 30 KiB and about 4.8 ms execution. No GIN or typed projection index
was justified by this fixture. This small-record local result does not establish
all-schema or production performance. Inputs/row counts/rewrites are bounded and
exports stream; no separate peak-memory stress benchmark was claimed.

## Artifacts and reproduction

Set `SCREENSHOT_DIR` to retain browser screenshots for layout review.

Use a disposable loopback TEST_DATABASE_URL and CHROMIUM_EXECUTABLE_PATH:

```sh
go build ./...
go vet ./...
go test ./...
go test -race ./...
```

The optional restore check additionally needs TEST_POSTGRES_CONTAINER named
`collections-verification-...`, belonging to that disposable endpoint, and the local
Docker client. It creates new source/restore databases, never overwrites an
existing database and requires database-creation permission in the fixture.
The verification PostgreSQL container used here was removed after the checks.

## Still pending

Publish/register the new independent repository and published images before
publishing parent pins or deployment configuration. A fresh parent clone cannot
initialize Collections before that handoff; local-up reports this before containers
start. Full Gateway sign-in/callback/sign-out and Caddy route acceptance
were not run against an operational stack. No Swarm rollout, DNS/TLS acceptance,
production load claim or external API acceptance is implied. The parent Caddy
runtime regression fixture now includes the new hostname for its next authorized
full-stack run. Charts, relationships, calculations and additional integrations remain deferred.

## Collections layout review, 2026-12-16

The production templates now use the Files and Notes header, frame dimensions,
sidebar spacing and workspace padding. Browser tests check the frame and heading
edges, query controls, icons, collection cards, table bounds and schema backfill
controls. Wide record tables scroll within the workspace.

Reviewed screenshots from the production handlers in Brave at 320, 390, 768,
1440 and 1920 pixels in English and Hungarian with both color schemes.
The collection list, table, record and schema screenshots and desktop transfer
dialogs are in `/tmp/collections-layout/` on the test machine. Set SCREENSHOT_DIR
to retain a fresh set. The test uses signed fixture requests and PostgreSQL 17.

Build, vet, ordinary and race suites, the separate database restore check,
production Docker build and parent localization checks passed. Live sign-in
and deployment remain outside this review.

## First field type selection, 2026-12-16

The create dialog offers all seven types on the first field. Browser tests
created a collection with a Boolean first field, saved a record with date and
decimal values, and checked that saved field types stay locked in the schema editor.
Reviewed creation screenshots and control alignment in English and Hungarian,
light and dark, at 320, 390, 768, 1440 and 1920 pixels. Build, vet, ordinary and
race suites with disposable PostgreSQL and Brave, the separate restore test,
production image build and parent localization checks passed.

## Collections rename, 2026-12-16

The local Compose app started with its own PostgreSQL instance. The root
returned HTTP 303 and both renamed static assets returned HTTP 200. Full
interactive sign-in remains pending. Build, vet, database, restore, browser,
race, localization, Landing and infra tests passed. Reviewed Overview and
Landing cards in both languages and themes at mobile, tablet and desktop
widths. Production images built locally. Swarm configuration passed with
example settings and validation image tags. No rollout was performed.

## Create from file, 2026-12-16

Build, vet, ordinary and race suites passed with disposable PostgreSQL 17,
including restore, retry receipt and partial quota rollback tests. Transfer
tests cover CSV ordering and markers, mixed and sparse JSON, exact numbers,
invalid inputs and fresh IDs for exported enums. Brave checked CSV preview,
replacement of a malformed file and JSON creation through the signed fixture.
Reviewed the Overview actions and preview in English and Hungarian, light and
dark, at mobile, tablet and desktop widths. Geometry checks ran at 320, 390,
768, 1440 and 1920 pixels. The production image build and parent localization
checks passed. No live deployment was tested.

## Administrator badge, 2026-12-16

Signed Chromium fixtures checked the green badge immediately after the username
link and verified their vertical centerlines in English and Hungarian, both
themes, at 320, 390, 768, 1440 and 1920 pixels. Inspected header screenshots
at mobile, tablet and desktop widths. Build, vet, tests, race tests, localization
and the runtime image build passed with a disposable PostgreSQL test database.

## Independent views, 2026-12-17

Implemented the reviewed Joins and Columns editor, separate Views navigation,
ordered headings, typed multi-source queries, source-record access and linked
deletion blockers. Existing saved queries remain available. Migration 2 retains
their identity and backfills restrictive source dependencies.

Build, vet, ordinary and race suites passed using disposable PostgreSQL 17 and
Brave. Parent make test-localization passed. The local production image built as
razcloud-collections:views-validation. No image was published or rollout performed.

New database tests exercise decimal joins across different numeric spellings,
inner/left unmatched results, two-page tuple identities, foreign owner rejection,
column headings, JSON export/import, primary/secondary deletion protection,
join-key schema protection, compatible schema conflicts, excess join fanout and
creation racing deletion. A populated version-1 schema upgrades with its record
and saved view preserved. Whole-database backup/restore preserves independent
definitions and restrictive dependencies as well as existing records and views.

Production-handler browser fixtures passed in English/Hungarian, light/dark,
at 320, 390, 768 and 1440 pixels. They cover direct view URLs, previews,
inner/left switching, saving, typed filters/sort, column movement and alias
persistence, new joined views, blocked deletion and a stable header across HTMX
navigation. Existing collection/browser flows passed too. Screenshots in
/tmp/collections-views were visually inspected across themes and viewport
categories. The review corrected narrow Cancel controls, active navigation and
mobile selectors. Tests check page bounds and browser exceptions. Live Gateway
sign-in, physical touch devices and production load acceptance remain pending.

The implementation bounds views to four distinct collections, 64 columns and
10,000 joined rows before filtering. Query timeouts and 8 MiB buffered exports
bound work. Pagination invalidates on source revisions. These are service limits,
not production capacity measurements.

## Manual Watchtower ingestion, 17 December 2026

Migration 3, the separate private mux, approval/management UI and atomic mapping/
append path were verified locally. Build, vet, full and race tests passed using a
dedicated disposable PostgreSQL 17 container on loopback and Chromium via Brave.
Runtime and Air images built locally. The existing migration compatibility test now
explicitly rolls back to migration 1 rather than assuming only one later migration.
The Views browser test explicitly waits for its asynchronously loaded editor before
clicking Columns; an intermittent race-run failure exposed that missing wait.

New component tests cover strict/duplicate/unknown JSON, bounded bodies and bearer
headers, public/private route separation, invalid/wrong/expired/consumed codes,
proof/source/owner mismatches, inactive expiry, activation replay, replacement
predecessor revision, removed/changed registration, concurrent identical events,
changed bytes, pause/resume, stale schema, revocation and collection deletion.
Signed admin requests cannot approve another owner's target. Inspection/cancellation
creates no approval or grant. Exact numbers, missing/null, native typed constants,
precision rejection and quota failure leave no partial rows, receipts or counters.
Ingestion receipts survive ordinary receipt expiry and record deletion; replay never
resurrects a deleted record. Revocation removes receipts only after making the grant
irreversibly unusable. Existing saved-view deletion protections remain tested.

The parent cross-app module passed under the race detector with production handlers,
signed loopback origins and independent pools. The browser approved price 42.75,
currency HUF and UTC observation time, rejected an expired Gateway assertion, ran
with a fresh assertion and retried a lost-after-commit response without a duplicate
or another source fetch. It ages retry metadata instead of waiting a real day.
Bilingual light/dark approval and Connections screenshots/geometry were checked at
320, 390, 768 and 1440 pixels. Representative screenshots were visually inspected,
including account icons, labels, consent checkbox and adjacent controls. Artifacts
remain under `/tmp/watchtower-collections-screenshots`.

Parent localization, startup/auth and ingestion interpolation checks passed; infra
helper tests and offline custom-domain Swarm schema checks passed. Local default,
storage-demo, broker-none and nondefault LOCAL_PORT were checked. Production settings
remain empty. No push, publication or deployment occurred. Live Gateway SSO,
generated Caddy routing, production TLS/network trust, load and operational restore
remain release acceptance. Read the private-ingestion reference and coordinated
release handoff before enabling. Additional integrations/unattended work are deferred.

The requested Connections navigation placement was subsequently moved below Views,
anchored to the sidebar bottom on desktop and last on mobile. The cross-app race
matrix and existing Collections/Views browser suites passed after the move, as did
localization. Updated screenshots were visually inspected in both themes.

## Overview actions, 17 December 2026

Reviewed Collections and Views headings, creation controls, card icons and
sidebar spacing in English and Hungarian, light and dark, at mobile, tablet
and desktop widths. The browser suite opens a saved view from Overview,
returns through the mobile selector and creates a view from its section.
Build, vet, full and race tests with disposable PostgreSQL and Brave, the
Collections image build, parent localization and cross-app race tests passed.

## Nested JSON viewer and URL links, 17 December 2026

Build, vet, full and race tests with disposable PostgreSQL and Brave, local
Docker image build and parent localization checks passed. The added ingestion
fixture passed separately with and without the race detector. It maps an object
containing an array and a large integer alongside an HTTP(S) link.

Inspected English and Hungarian light/dark screenshots at mobile, tablet and
desktop widths. Browser checks cover nested expansion, exact integer display,
viewer fit, focus restoration and link independence from row editing. Link
navigation was intercepted to keep the fixture offline. Older browser fallback
was not exercised.

## Configurable capacity limits (2026-12-17)

- Build, vet, full suite (153 passes with browser coverage), and race suite
  (143 passes; browser opt-in omitted) passed against an isolated loopback
  PostgreSQL 17 container with temporary schemas. The optional whole-database
  restore test was not enabled for this change.
- Added coverage for missing/empty defaults, environment overrides, CLI precedence,
  invalid/nonpositive/overflow values, owner-scoped collection caps, row caps on
  manual writes/imports/create-from-file, atomic import rollback, logical byte
  quotas on edits/imports/schema rewrites, shrinking/deleting above lowered quotas,
  configured Watchtower ingestion row/byte caps, independent store settings and
  export beyond the former 10,000-row cap.
- Parent localization checks, default/storage-demo Compose validation and Swarm
  offline validation passed with example-only placeholder image selections.
  Custom capacity settings were checked in Compose output and through Make's
  exports into Swarm container configuration. Operator environments were untouched.
- Production image built locally as `razcloud-collections:limits-validation`.
  No publication, push or deployment was performed.

## Streaming imports

Go build, vet, full and race tests passed with disposable loopback PostgreSQL 17
and Brave. Parent localization checks and the local Docker build passed.
The browser suite measured the ten-record CSV request with quoted newlines,
created 1,001 records from JSON and exercised append. Progress screenshots
use a simulated 40% upload event. Inspected preview and progress in English
and Hungarian, light and dark, at mobile, tablet and desktop widths.
Transfer tests covered CSV over 5 MiB and malformed JSON after the sample.
Database tests verified rollback at row 1,010, retry identity and changed
content following an identical prefix. No live proxy or production load test.

## Owner quota for imports

Build, vet, full and race tests passed with disposable PostgreSQL 17 and Brave.
Preview and apply accepted a file exactly at a configured 128-byte owner quota
and rejected one extra byte. The multipart overhead was excluded. Existing
cross-collection quota and rollback tests passed. Inspected preview screenshots
at mobile, tablet and desktop widths in both themes and languages. Parent
localization checks and the local Docker image build passed.

## Record inspection

The PostgreSQL and Brave browser suite exercised keyboard inspection, JSON
and URL controls, editing and joined source navigation. Inspected English
and Hungarian screenshots in both themes at 390, 768 and 1440 pixels.

## Joined query timing

On disposable PostgreSQL 17, a left equality join of two fresh 5,000-row
collections on unique text values with one displayed column timed out at
5 seconds before ANALYZE and took 48–49 ms afterwards. With nested loops
discouraged for joined queries, a single materialized join and projection
limited to displayed, sorted and filtered fields, timings were 18 ms fresh
and 13–16 ms analyzed. These are local samples, not latency guarantees.
The existing composite indexes scope records by owner and collection.
PostgreSQL can build hash tables on the requested typed keys at query time,
avoiding separate per-field indexes for arbitrary user schemas.

## Join limit

Build, vet, PostgreSQL and browser tests, the race suite and runtime image
build passed. Focused database tests also verified a fourth join, preservation
after lowering the cap and refusal of new or changed over-limit joins.
