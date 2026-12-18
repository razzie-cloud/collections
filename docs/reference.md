# Service reference

Collections is private, with no external API compatibility promise. Signed Gateway
UUIDs scope every collection, schema, record, view and receipt, including admins.
The app verifies issuer, exact public audience, times, method/URI and UUID/name;
key discovery is mandatory and fails closed. Mutation Origin must match exactly.
Request content, tokens, record URLs and backend errors stay out of logs.

## Storage and writes

Go 1.27, pgx and append-only Goose migrations follow Planner. Composite foreign
keys include owner and collection, including references to immutable schemas.
The current schema pointer is deferred so collection/schema creation is atomic.
Only explicitly confirmed, unreferenced collection deletion cascades data. Receipts outlive
collection deletion to prevent a retried create resurrecting deleted data.

All writes first lock an owner usage row, then the collection and any affected
record/view on the same connection. Statement/lock/transaction budgets are bounded.
Record edits/deletes check schema and row revisions. Collection edits/deletion
check metadata, schema and data revisions. View changes increment metadata revisions
because they can invalidate reviewed schema dependencies. Schema rewrites increment
row revisions and data revisions; compatible unchanged rows can retain their old
validation schema reference. Record writes increment the collection data revision.

Creation/import receipts bind owner/request UUID, operation and request digest.
Identical retries replay their original result for 24 hours; changed content with
the same key conflicts. Expired receipts are purged in batches of 100 per owner
write. Deleted collections never become accessible through a receipt.

Fields support text, absolute HTTP(S) URL, bounded decimal, boolean, ISO date,
enum and structured JSON. Field and enum choice UUIDs remain stable on rename or
reorder. Labels are distinct, nonblank and bounded to 100 characters. Required
values must be present/non-null. Unknown fields, duplicate object keys (at any
level), NUL, malformed types and JSON depth above 32 are rejected before JSONB.
Numbers use decimal strings: at most 18 digits total and six fractional digits,
without exponent notation. JSON numbers remain lossless; exponent expansion is
bounded to 1,024 and canonicalized before byte accounting. URLs are never fetched.

Capacity defaults are 128 collections per owner, 10,000 rows per collection and
100 MiB of compact logical record data per owner. Configure them at startup:

| Environment variable | CLI flag | Default |
| --- | --- | --- |
| `MAX_JOINS` | `--max-joins` | `3` (0–12) |
| `MAX_ROWS` | `--max-rows` | `10000` |
| `MAX_COLLECTIONS` | `--max-collections` | `128` |
| `MAX_OWNER_BYTES` | `--max-owner-bytes` | `104857600` (bytes) |

Missing or empty variables use the defaults; flags take precedence. Values must
be positive decimal integers except that zero disables new joins for `MAX_JOINS`.
Invalid values stop startup. `MAX_ROWS` must fit
PostgreSQL's row-count integer (at most 2,147,483,647); `MAX_OWNER_BYTES` must fit
a signed 64-bit integer. These settings apply uniformly to every owner, including
admins, and all replicas must use the same values. Restart/recreate the service
after changing them. Parent Compose and Swarm use `COLLECTIONS_MAX_ROWS`,
`COLLECTIONS_MAX_JOINS`, `COLLECTIONS_MAX_COLLECTIONS` and `COLLECTIONS_MAX_OWNER_BYTES` in their `.env`.
Lowering limits preserves existing data: growth beyond the new limits is refused,
while shrinking edits and deletion remain available. Exports also enforce the
configured row/byte bounds and can fail if existing data exceeds lowered limits.
There is no per-upload row cap. Joined views retain their independent bounds.

Other limits are 64 fields, 128 choices per enum, 256 schema versions, 64 saved
views per collection, 64 KiB per schema/record and 16 KiB per query.
Logical quota excludes schema history, views, receipts and PostgreSQL overhead.
Schema rewrites above 8 MiB of rewritten values are refused. These are MVP limits,
not an assertion that every possible operation at every limit fits every machine.

Schema preview validates the ordered proposal/backfills, scans affected records
and lists broken view IDs. Apply recomputes under locks and requires the same
metadata/schema/data revisions, digest and affected count. Removing stored keys
also needs explicit confirmation. Referenced field removal, invalid backfills,
in-use choice removal and all existing-field type conversions are refused.
Publish schema, rewrite values and advance view revisions in one transaction.
Timeout/conflict requires a new preview; there is no partial backfill.

## Queries and transfer

Queries select stable field IDs, literal case-insensitive text search, AND filters
and one typed sort. Operators are equality/missing, number/date ranges and literal
text contains. JSON supports only missing checks. No arbitrary JSON paths or SQL.
All keys and values bind; fixed server mappings choose SQL expressions. Default
order is updated time descending; explicit sorts place null/missing last in both
directions, then use the ID in the same direction. Pages have 50 records. Cursors
bind owner, collection, query and current schema. Concurrent edits may move rows
between pages. Selected columns alone leave the query boundary.

Overview offers **Create from file** alongside manual creation. Choose a CSV with
headers, a JSON array of objects or a Collections JSON export. Review up to ten
sample rows, the inferred types and the editable filename-based name. At least
one record is required. CSV keeps header order. JSON arrays use the sorted union
of keys in the sample. Later rows must match that schema. Inferred fields are optional. Missing and null values
do not determine types. Empty CSV strings count as text. CSV recognizes exact
decimals and lowercase true/false. JSON uses native booleans, numbers and nested
objects/arrays. Both recognize ISO dates and HTTP(S) URLs. Mixed columns, numeric
identifiers with leading zeros and unsupported decimal formats fall back to text.
Collections exports retain field order, types, required flags and enum labels
with fresh field and choice IDs.

POST to `/collections/new/import/preview` and `/collections/new/import/apply`
uses the same multipart limits as append. Apply verifies the sample digest, repeats
inference and validation, then writes the schema, records, usage and retry receipt
in one transaction. Retry identity includes the name, format and file digest.

For both creation and append, the browser sends only the prefix through the
tenth logical record for preview (including any CSV header). Quoted line breaks
stay within a record. Confirming sends the full UTF-8 file.
Both requests use `MAX_OWNER_BYTES` for the file itself, excluding multipart
overhead. The stored JSON must fit the owner's remaining quota across all
collections. File size and stored size can differ, and only the stored records
count toward usage. The progress bar shows bytes uploaded and
switches to an indeterminate indicator during database work. The server allows
ten minutes for apply. Provide writable temporary space for concurrent uploads.
Each upload streams into a private temporary file, removed when the request
ends. Before taking database locks, Collections checks the reviewed prefix
using `preview_bytes` and `file_digest` and hashes the entire file for retries.
The first ten rows establish the mapping. Further inserts use batches of up to
128 records in the same transaction. Collection and owner quotas still apply.

For append, mapping is source header/key to field UUID; an explicit empty target ignores
that column. Defaults match IDs/labels. Envelope schema IDs and enum IDs are hints:
they map to current labels/choices and never select an owner, ID or overwrite.
Preview returns keys, up to ten samples and row errors. Apply validates
the whole input and reports errors from the first failing batch with absolute
record numbers. Retry with the same file, mapping, schema revision and request UUID.
The entire import rolls back on any error or quota failure.

CSV `\N` means absent and `\0` means null; double a leading backslash for literal
text beginning with one. Empty CSV text remains an empty string. Boolean/JSON
cells use JSON; dates/decimal strings retain their spelling, enum cells use labels.
Spreadsheet-safe exports prefix formula-like text and headers with an apostrophe,
including whitespace-prefixed formulas. This deliberately changes text; use JSON
for exact transfer. JSON exports contain `{schema:[...],records:[{fieldID:value}]}`.
Structured JSON numbers remain exact through the browser editor and transfer.
Exports stream a filtered or whole set from a bounded repeatable-read snapshot,
with attachment/no-store headers. A failed stream is aborted; discard incomplete
files. Keep the schema before records in a Collections JSON export.

## Browser and HTTP

The collection sidebar and whole-surface collection links use HTMX app-region
swaps, retaining the account header. Real hrefs support direct loading, URL/history
updates and fresh history restoration; private history snapshots are disabled.
Generated editors preserve required/unset/null states and decimal/JSON precision.
Conflicts keep drafts with an explicit revision reload. Removed fields remain
available for copying during record draft reload. The schema editor separates
preview from commit. A narrow table scrolls horizontally; editors fit the viewport.

All planned browser routes are implemented under `/collections`: list/create;
GET/PATCH/DELETE `/{id}`; schema preview/apply; query; record GET/create/PATCH/DELETE;
view create/PATCH/DELETE; import preview/apply; export. GET collection with
`Accept: application/json` supplies current metadata/schema/views for explicit
reload. Other navigable GETs render full HTML or the complete app fragment.
Bodies use strict JSON, except streaming multipart import with one `file` and one
JSON `metadata` part. Queries/search values never go into URLs. Absent/foreign
IDs return 404, stale revisions 409, oversized bodies 413, field errors 422 keyed
by stable ID. Imports also return row errors. Personal responses are no-store.

English source and Hungarian catalogs drive server/browser/error copy. Catalog
filenames register languages automatically. Responses set Content-Language and
Vary for negotiation. User content and machine values remain literal. Account
links use the verified public Gateway issuer; admin badges use signed roles.

## Configuration and runtime

Flags mirror environment names: SERVICE_PORT/--port (8080), ORIGIN/--origin
(required public app origin), LANDING_ORIGIN/--landing-origin (cloud home),
ACCESS_GATEWAY_URL/--access-gateway-url (mandatory key discovery),
POSTGRES_URI/--postgres-uri or POSTGRES_URI_FROM/--postgres-uri-from,
POSTGRES_PASSWORD_FILE/--postgres-password-file, BROKER_TOKEN_FILE/--broker-token-file,
BROKER_CA_FILE/--broker-ca-file, LOG_LEVEL/--log-level (INFO).
Direct PostgreSQL takes precedence over broker discovery. Discovery uses a bounded
scoped-token request with optional verified broker CA; credentials never enter logs.

Startup has a 90-second deadline for discovery/connect/migrations/key fetch.
Readiness checks PostgreSQL in the background with two-second deadlines,
ten-second intervals and thirty-second stale expiry. Probes are private-host
GET/HEAD only. The binary's healthcheck subcommand uses loopback. Server timeouts,
header/body bounds, classified JSON logs and graceful shutdown follow Planner.

Parent Compose builds the Air image at collections.localhost with a scoped
postgres/collections grant prepared by local-up. Swarm runs two replicas, mounts the
scoped token for UID 10001, uses authenticated TLS discovery and COLLECTIONS_IMAGE_TAG.
Proxy policies strip identity, authenticate non-asset routes, copy verified
assertions and permit only public GET/HEAD bundled assets. No affinity is required.

## Independent views

Views appear in their own sidebar section and open at /views/{id}. The main
editor follows docs/mockups with Joins and Columns tabs, ordered fields, custom
headings, a three-row preview and explicit saves. Each view chooses one primary
collection and up to MAX_JOINS distinct joined collections. After a reduction,
existing views can keep their joins or remove trailing joins. Over-limit
queries and exports must supply the saved view_id for owner-scoped verification.
Deploy the updated UI and server on every replica before raising the limit. Left and inner equality
joins accept matching text, URL, decimal, Boolean or date types. Missing/null
values do not match. Enum and structured JSON join keys, self joins, nested views,
aggregations and calculations are outside this version. Click a row or press Enter
to inspect its labeled values. Collection rows include hidden fields and offer
Edit record. Joined rows show the view columns and offer Source records for
editing the underlying entries. Joined results themselves are read-only.

Definitions bind qualified collection/field UUIDs, ordered unique headings,
AND filters and one typed sort. PostgreSQL joins owner-scoped aliases of records;
fixed mappings and bound parameters supply all expressions. Searches use visible
text columns. Sorting uses explicit null placement and the source record ID tuple
as the final tie-breaker. Pages contain 50 rows. Cursors bind owner, full definition,
source metadata, schema and data revisions. A source change requires restarting
pagination. Joins exceeding 10,000 rows before filtering are refused, and each
query has a five-second statement budget. These limits do not establish production
performance for every allowed schema.

The service permits 256 views per owner. Legacy collection-based creation also
retains its 64-per-collection cap. Definitions are bounded to 32 KiB and at most
64 displayed fields. Exports follow the visible field order and headings, preserve
JSON precision and use the existing spreadsheet-safe CSV encoding. JSON exports
use independent field UUIDs and optional fields so unmatched left-join values
can be imported into a new collection. Exports buffer
at most 8 MiB of record values before writing. Multiple pages must have identical
source revision bindings or the export fails before sending a body.

Migration 2 retains existing view IDs, names, definitions and revisions, adds
owner/view uniqueness and backfills view_sources. Existing saved queries are
also available through the independent view editor. Their legacy routes remain
compatible until edited in the new editor. Saving there stores the qualified
definition. Every primary and joined source has an owner-scoped restrictive
foreign key. Deleting a collection is blocked until every referencing view is
removed or edited. The dialog links to those views. The previous behavior of
cascading saved-view deletion is intentionally replaced.

View writes lock owner usage and affected collections in ID order, then update
the definition, dependency rows and affected metadata revisions atomically.
Schema previews inspect every dependent view, including columns, joins, filters
and sort fields. Removing referenced fields is blocked. Compatible schema changes
advance dependent view revisions. Stale view writes return conflicts and preserve
the browser draft. Reload view sources explicitly refreshes revisions without
automatically submitting that draft.

GET /views/new and /views/{id} render full pages or HTMX fragments. POST /views,
PATCH/DELETE /views/{id}, POST /views/query and POST /views/export use strict JSON,
verified signed identity, the existing Origin policy and no-store responses.
No new services, database credentials or local prerequisites are required.

## Private Watchtower ingestion

A signed owner can approve one saved Watchtower source into an existing collection
at `/connections/new`. This browser fragment handoff uses a random S256 proof and
an expiring single-use code; both apps verify their own Gateway requests. No
Gateway assertion is forwarded or stored. `/connections` remains available with
private ingestion disabled and permits revision-checked pause/resume and confirmed
revocation. Admins have ordinary owner scope. Mapping review starts a replacement
pairing in Watchtower; activation atomically revokes the explicitly reviewed
predecessor. Existing records survive revocation.

`INGEST_PORT`/`--ingest-port` and `INGEST_CLIENTS`/`--ingest-clients` default to unset.
Set both, or neither. An enabled empty JSON registry `{}` denies every producer.
Initially the only supported registry entry is `watchtower` mapped to its exact
public origin. The callback is fixed at `/connections/collections/callback` on
that origin. Invalid, duplicate or partial settings fail startup without their
values appearing in errors. The listener binds separately from SERVICE_PORT;
both binds must succeed, and both servers drain during shutdown. It has no
browser routes, cookies, probes, redirects, CORS or public proxy route.

The private mux exposes only POST `/v1/ingest/exchange`, `/activate`, `/append`
and `/revoke` (all paths share `/v1/ingest`). Control and response bodies are
bounded to 8 KiB; append bodies to 128 KiB. JSON envelopes reject duplicate keys
at any depth, unknown/case-aliased fields, trailing data, invalid UTF-8,
compression and query parameters. Activation/append/revoke require one exact
Bearer header. Collections stores only a SHA-256 secret digest, rechecks current
registration and derives owner/target from the authenticated grant. Invalid,
expired, unknown, revoked and disallowed credentials all return generic 401.

Migration 3 adds approvals, grants and ingestion receipts with composite owner,
collection and schema foreign keys. Approval codes expire after two minutes;
inactive grants after ten. Owner writes opportunistically remove expired
approvals and retire expired inactive grants in batches. There is a per-owner
pending limit, a bounded private request semaphore and an exchange request rate
cap. No autonomous network work runs.

Appends lock usage, target and grant in that order. The original request digest
and `(grant_id,event_id)` receipt survive for the entire usable grant lifetime,
independently of record deletion and the ordinary 24-hour receipt sweep.
Identical replay acknowledges the original commit; changed bytes return
`event_conflict`. Only irreversible revocation or collection deletion removes
these receipts. Schema apply atomically marks live grants stale, and previews
list affected sources. New writes then return `schema_changed`; remapping needs
explicit consent and a new grant. Saved-view deletion protections are preserved.

Mappings target stable field IDs and use the whole selected JSON value, one
literal top-level key, fixed six-digit UTC observation text, UTC date or a typed
constant. At least one data mapping and every required field are mandatory.
Missing and null remain distinct. Native types are checked with the normal
model validator; number inputs expand exactly to decimal strings, without
float64, rounding or truncation. Records, quotas, counts, revisions, receipts and
statistics commit together through the existing append implementation.

For example, suppose Watchtower selects the following object.

```json
{"details":{"sensors":[{"reading":9007199254740993}]},"link":"https://example.org/device"}
```

Create a JSON field and a URL field. During pairing, choose **Object key** for
both and enter `details` and `link` respectively. The JSON field stores the whole
subtree. To keep the entire response in one JSON field, choose **Whole selected
value**. To start deeper in the document, select that path in Watchtower first.
Collections treats dots in a key as literal characters.

In a collection or view, open the JSON preview to expand objects and arrays.
Braces show the number of keys and brackets show the array length. Browsers
without JSON reviver source support show exact text for data containing numbers.
HTTP(S) links open in a new tab. Click elsewhere on the row to open the record.

`204` acknowledges commit or identical replay. `409 paused` and `quota_exceeded`
are retryable after owner action; `schema_changed` needs reconnection;
`event_conflict` needs investigation. `422 invalid_record` includes at most twenty
stable field IDs and generic codes, without values. Temporary errors use 429/503.
The private API provides no record reads, updates, deletes, collection creation,
listing or remapping.

The private listener is plain HTTP. Hosts, service discovery, proxies and the
entire network path must be trusted: observers can copy a durable bearer secret,
and an active intermediary can change data or acknowledgements. Docker network
membership does not authenticate a process or isolate a wildcard listener from
other attached networks. This custom flow borrows S256 from RFC 7636 and does
not claim OAuth compliance or the TLS protection required by RFC 6750. The
upgrade path is verified private server TLS without changing grants or mappings.

Back up the full database as secret material. Roll out compatible disabled
binaries/migrations first, then enable Collections before Watchtower with
consistent registries on every replica. Disable sending before disabling the
listener. Revoke compromised grants and reconnect. After a restore keep ingestion
off, invalidate restored grants and pending approvals, discard Watchtower's stale
pairings/queued deliveries/credentials and reconnect before resuming. Never drop
records or schemas to roll back the integration. A channel secret alone cannot
check Gateway account state; disabling an account blocks new signed manual
requests but is not immediate receiver-side grant revocation. Revoke grants
manually when required. Schedules and unattended delivery need a separate Gateway
eligibility and transport review.
