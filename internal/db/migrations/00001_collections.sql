-- +goose Up
CREATE TABLE owner_usage (
 owner uuid PRIMARY KEY,
 logical_bytes bigint NOT NULL DEFAULT 0 CHECK(logical_bytes >= 0)
);
CREATE TABLE collections (
 owner uuid NOT NULL REFERENCES owner_usage(owner),
 id uuid NOT NULL,
 name text NOT NULL,
 revision bigint NOT NULL DEFAULT 1 CHECK(revision > 0),
 data_revision bigint NOT NULL DEFAULT 1 CHECK(data_revision > 0),
 schema_revision bigint NOT NULL DEFAULT 1 CHECK(schema_revision > 0),
 row_count integer NOT NULL DEFAULT 0 CHECK(row_count >= 0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(owner,id)
);
CREATE TABLE schemas (
 owner uuid NOT NULL,
 collection_id uuid NOT NULL,
 revision bigint NOT NULL CHECK(revision > 0),
 fields jsonb NOT NULL CHECK(jsonb_typeof(fields) = 'array'),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(owner,collection_id,revision),
 FOREIGN KEY(owner,collection_id) REFERENCES collections(owner,id) ON DELETE CASCADE
);
ALTER TABLE collections ADD CONSTRAINT collection_schema_fk FOREIGN KEY(owner,id,schema_revision) REFERENCES schemas(owner,collection_id,revision) DEFERRABLE INITIALLY DEFERRED;
CREATE TABLE records (
 owner uuid NOT NULL,
 collection_id uuid NOT NULL,
 id uuid NOT NULL,
 revision bigint NOT NULL DEFAULT 1 CHECK(revision > 0),
 schema_revision bigint NOT NULL,
 data jsonb NOT NULL CHECK(jsonb_typeof(data) = 'object'),
 logical_bytes integer NOT NULL CHECK(logical_bytes >= 0 AND logical_bytes <= 65536),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(owner,collection_id,id),
 FOREIGN KEY(owner,collection_id) REFERENCES collections(owner,id) ON DELETE CASCADE,
 FOREIGN KEY(owner,collection_id,schema_revision) REFERENCES schemas(owner,collection_id,revision)
);
CREATE INDEX record_recent ON records(owner,collection_id,updated_at DESC,id DESC);
CREATE TABLE views (
 owner uuid NOT NULL,
 collection_id uuid NOT NULL,
 id uuid NOT NULL,
 name text NOT NULL,
 revision bigint NOT NULL DEFAULT 1 CHECK(revision > 0),
 schema_revision bigint NOT NULL,
 definition jsonb NOT NULL,
 PRIMARY KEY(owner,collection_id,id),
 FOREIGN KEY(owner,collection_id) REFERENCES collections(owner,id) ON DELETE CASCADE,
 FOREIGN KEY(owner,collection_id,schema_revision) REFERENCES schemas(owner,collection_id,revision)
);
-- Receipts deliberately outlive deletion: a lost create response must never recreate data.
-- Result IDs are opaque JSON, not relational membership or authorization references.
CREATE TABLE receipts (
 owner uuid NOT NULL REFERENCES owner_usage(owner),
 request_id uuid NOT NULL,
 operation text NOT NULL,
 digest text NOT NULL,
 result jsonb NOT NULL,
 expires_at timestamptz NOT NULL DEFAULT (clock_timestamp() + interval '24 hours'),
 PRIMARY KEY(owner,request_id)
);
CREATE INDEX receipt_expiry ON receipts(owner,expires_at);

-- +goose Down
DROP TABLE receipts;
DROP TABLE views;
DROP TABLE records;
ALTER TABLE collections DROP CONSTRAINT collection_schema_fk;
DROP TABLE schemas;
DROP TABLE collections;
DROP TABLE owner_usage;
