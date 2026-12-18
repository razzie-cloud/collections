# Collections development

Independent Go module `github.com/razzie-cloud/collections`, registered as a parent
Git submodule. Keep source in this repository. Publish component commits before
parent pins, and publish compatible images before deployment.

- PostgreSQL is authoritative for collections, immutable schemas, records, views,
  usage and retry receipts. Back up the entire database, including Goose state.
  Append migrations after release. No Redis, S3, queue or shared/public routes.
- Every browser application request verifies signed Gateway identity. Every dependent key
  and SQL lookup includes owner and collection. Admins remain ordinary owners.
  Preserve exact host/Origin checks, private probes, bounded bodies and no-store.
- Lock owner usage before collection, then record/view, using one transaction.
  Schema/data/row revisions and receipts commit together. Never retain a lock
  while a user reviews a preview. Failed operations must leave no partial writes.
- Field/choice IDs are stable; labels and order are user data. Reject duplicate
  JSON keys before conversion to JSONB. Keep decimal strings lossless and bound
  structured JSON exponent expansion before quota accounting. Never fetch URLs.
- Independent views use restrictive owner-scoped view_sources keys for every
  primary/joined collection. Schema previews inspect all dependent views. Maintain
  the configured join limit and 64-column/10,000-joined-row bounds and source-bound pagination.
- Queries use fixed operator/cast mappings and bound parameters. Cursors bind
  owner, collection, schema and the entire query. Keep typed order, explicit null
  placement and ID tie-breaking. No user SQL, JSON paths or custom indexes.
- Imports append all or none and revalidate under the collection lock. Retain the
  file digest, mapping and schema on retry. CSV has escaped unset/null markers;
  JSON is the exact transfer format. CSV neutralizes formula-like headers/text.
- Embed local PicoCSS/HTMX, shared logo and identical account-header.css. Preserve
  the stable shell, direct URLs, fresh history and draft guards. Inspect alignment
  in screenshots and geometry at mobile/tablet/desktop in both themes/languages.
- Fixed interface copy and errors use English source keys with Hungarian entries
  in internal/web/locale/hu.json. New catalog files automatically join negotiation
  and browser messages. User labels/records remain literal. Localize native-control
  replacements, validation and accessible names together.
- Format Go; run build, vet, tests, race, image and disposable DB/browser checks.
  Run the parent's make test-localization. Record actual passes/skips in docs.
  Never test against real accounts, databases or an operational Swarm.
- Parent orchestration stays in the parent and Swarm code in infra. Publishing,
  pushing, tags and deployment require separate authorization.

The optional ingestion listener has its own mux and channel-secret authorization;
never mount it on SERVICE_PORT or add a proxy route. Read docs/reference.md's private
Watchtower contract. Only credential resolution is global; derive owner/target then
lock usage, sorted collections and grants. Reuse appendRows/model validation and
keep ingestion receipts independent of 24-hour browser receipts and record deletion.
Schema apply stales grants atomically. Revocation/management must work with ingestion
disabled. The plain HTTP limitation and restore/reconnect procedure are intentional;
do not add background network work or claim OAuth compliance.
