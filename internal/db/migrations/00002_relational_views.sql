-- +goose Up
ALTER TABLE views ADD COLUMN joined jsonb;
ALTER TABLE views ADD CONSTRAINT views_owner_id UNIQUE(owner,id);
ALTER TABLE views DROP CONSTRAINT views_owner_collection_id_fkey;
ALTER TABLE views ADD FOREIGN KEY(owner,collection_id) REFERENCES collections(owner,id) ON DELETE RESTRICT;
CREATE TABLE view_sources (
 owner uuid NOT NULL,
 view_id uuid NOT NULL,
 collection_id uuid NOT NULL,
 PRIMARY KEY(owner,view_id,collection_id),
 FOREIGN KEY(owner,view_id) REFERENCES views(owner,id) ON DELETE CASCADE,
 FOREIGN KEY(owner,collection_id) REFERENCES collections(owner,id) ON DELETE RESTRICT
);
CREATE INDEX view_sources_collection ON view_sources(owner,collection_id);
INSERT INTO view_sources SELECT owner,id,collection_id FROM views;
-- +goose Down
DROP TABLE view_sources;
ALTER TABLE views DROP COLUMN joined;
ALTER TABLE views DROP CONSTRAINT views_owner_id;
ALTER TABLE views DROP CONSTRAINT views_owner_collection_id_fkey;
ALTER TABLE views ADD FOREIGN KEY(owner,collection_id) REFERENCES collections(owner,id) ON DELETE CASCADE;
