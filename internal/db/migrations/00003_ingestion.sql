-- +goose Up
CREATE TABLE ingest_approvals (
 owner uuid NOT NULL REFERENCES owner_usage(owner),
 code_digest text PRIMARY KEY,
 client text NOT NULL, origin text NOT NULL, callback text NOT NULL,
 source jsonb NOT NULL, challenge text NOT NULL,
 collection_id uuid NOT NULL, schema_revision bigint NOT NULL,
 mapping jsonb NOT NULL,
 previous_id uuid, previous_revision bigint,
 expires_at timestamptz NOT NULL DEFAULT (clock_timestamp()+interval '2 minutes'),
 FOREIGN KEY(owner,collection_id,schema_revision) REFERENCES schemas(owner,collection_id,revision) ON DELETE CASCADE
);
CREATE INDEX ingest_approval_expiry ON ingest_approvals(expires_at);
CREATE INDEX ingest_approval_owner ON ingest_approvals(owner);
CREATE TABLE ingest_grants (
 id uuid PRIMARY KEY,
 owner uuid NOT NULL,
 collection_id uuid NOT NULL, schema_revision bigint NOT NULL,
 client text NOT NULL, origin text NOT NULL, monitor uuid NOT NULL,
 source jsonb NOT NULL, mapping jsonb NOT NULL,
 secret_digest text NOT NULL,
 status text NOT NULL CHECK(status IN ('inactive','active','paused','stale','revoked')),
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
 previous_id uuid, previous_revision bigint,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 activated_at timestamptz, last_accepted_at timestamptz,
 accepted_count bigint NOT NULL DEFAULT 0,
 UNIQUE(owner,collection_id,id),
 FOREIGN KEY(owner,collection_id,schema_revision) REFERENCES schemas(owner,collection_id,revision) ON DELETE CASCADE
);
CREATE UNIQUE INDEX ingest_one_live ON ingest_grants(owner,client,monitor) WHERE status IN ('active','paused','stale');
CREATE INDEX ingest_owner_target ON ingest_grants(owner,collection_id);
CREATE INDEX ingest_inactive_expiry ON ingest_grants(created_at) WHERE status='inactive';
CREATE TABLE ingest_receipts (
 owner uuid NOT NULL, collection_id uuid NOT NULL,
 grant_id uuid NOT NULL, event_id uuid NOT NULL, digest text NOT NULL,
 PRIMARY KEY(grant_id,event_id),
 FOREIGN KEY(owner,collection_id,grant_id) REFERENCES ingest_grants(owner,collection_id,id) ON DELETE CASCADE
);
-- +goose Down
DROP TABLE ingest_receipts,ingest_grants,ingest_approvals;
