package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/model"
)

type SchemaChange struct {
	Revisions
	Fields        []model.Field `json:"fields"`
	Backfill      model.Values  `json:"backfill"`
	PreviewDigest string        `json:"preview_digest"`
	AffectedCount int           `json:"affected_count"`
}
type SchemaPreview struct {
	Before           []model.Field `json:"before"`
	After            []model.Field `json:"after"`
	AffectedRows     int           `json:"affected_rows"`
	RemovedValues    int           `json:"removed_values"`
	BackfilledValues int           `json:"backfilled_values"`
	BrokenViews      []string      `json:"broken_views"`
	Digest           string        `json:"digest"`
	AffectedSources  []Grant       `json:"affected_sources"`
}
type rewrite struct {
	ID      string
	Raw     []byte
	OldSize int
}

func planSchema(ctx context.Context, tx *sql.Tx, owner uuid.UUID, c Collection, in SchemaChange) (SchemaPreview, []rewrite, error) {
	p := SchemaPreview{Before: c.Fields, After: in.Fields, BrokenViews: []string{}}
	grants, err := tx.QueryContext(ctx, `SELECT `+grantColumns+` FROM ingest_grants g JOIN collections c ON(c.owner,c.id)=(g.owner,g.collection_id) WHERE g.owner=$1 AND g.collection_id=$2 AND g.status IN ('active','paused','stale') ORDER BY g.id`, owner, c.ID)
	if err != nil {
		return p, nil, err
	}
	for grants.Next() {
		g, e := scanGrant(grants)
		if e != nil {
			grants.Close()
			return p, nil, e
		}
		p.AffectedSources = append(p.AffectedSources, g)
	}
	err = grants.Err()
	grants.Close()
	if err != nil {
		return p, nil, err
	}
	if !same(c, in.Revisions) {
		return p, nil, model.ErrConflict
	}
	if c.SchemaRevision >= model.MaxSchemas {
		return p, nil, model.ErrLimit
	}
	if e := model.ValidateSchema(in.Fields); e != nil {
		return p, nil, e
	}
	for _, f := range in.Fields {
		if old, ok := model.FieldByID(c.Fields, f.ID); ok && old.Type != f.Type {
			return p, nil, model.FieldErrors{f.ID: "Field types cannot be changed."}
		}
	}
	for id, v := range in.Backfill {
		f, ok := model.FieldByID(in.Fields, id)
		if !ok || !model.ValidateValue(f, v) {
			return p, nil, model.FieldErrors{id: "This value does not match the field type."}
		}
	}
	views, e := listRelational(ctx, tx, owner, c.ID)
	if e != nil {
		return p, nil, e
	}
	for _, v := range views {
		for i := range v.Sources {
			if v.Sources[i].ID == c.ID {
				v.Sources[i].Fields = in.Fields
			}
		}
		if _, err := resolve(v.Definition, v.Sources); err != nil {
			p.BrokenViews = append(p.BrokenViews, v.ID)
		}
	}
	rows, e := tx.QueryContext(ctx, `SELECT id,data,logical_bytes FROM records WHERE owner=$1 AND collection_id=$2 ORDER BY id`, owner, c.ID)
	if e != nil {
		return p, nil, e
	}
	defer rows.Close()
	changes := []rewrite{}
	size := 0
	for rows.Next() {
		var id string
		var raw []byte
		var oldSize int
		if e = rows.Scan(&id, &raw, &oldSize); e != nil {
			return p, nil, e
		}
		var values model.Values
		if e = model.Decode(raw, &values); e != nil {
			return p, nil, e
		}
		changed := false
		for key := range values {
			if _, ok := model.FieldByID(in.Fields, key); !ok {
				delete(values, key)
				p.RemovedValues++
				changed = true
			}
		}
		for _, f := range in.Fields {
			if values[f.ID] == nil {
				if v, ok := in.Backfill[f.ID]; ok {
					values[f.ID] = v
					p.BackfilledValues++
					changed = true
				}
			}
		}
		if e = model.ValidateValues(in.Fields, values); e != nil {
			return p, nil, e
		}
		if changed {
			raw, _ = json.Marshal(values)
			size += len(raw)
			if size > 8<<20 {
				return p, nil, model.ErrLimit
			}
			changes = append(changes, rewrite{id, raw, oldSize})
			p.AffectedRows++
		}
	}
	if e = rows.Err(); e != nil {
		return p, nil, e
	}
	p.Digest = model.Digest(struct {
		ID                string
		Revisions         Revisions
		Fields            []model.Field
		Backfill          model.Values
		Affected, Removed int
		Sources           []Grant
	}{c.ID, Revisions{Revision: c.Revision, SchemaRevision: c.SchemaRevision, DataRevision: c.DataRevision}, in.Fields, in.Backfill, p.AffectedRows, p.RemovedValues, p.AffectedSources})
	return p, changes, nil
}
func (s *Store) PreviewSchema(ctx context.Context, owner uuid.UUID, id string, in SchemaChange) (SchemaPreview, error) {
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if e != nil {
		return SchemaPreview{}, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `SET LOCAL statement_timeout='8s'`); e != nil {
		return SchemaPreview{}, e
	}
	c, e := readCollection(ctx, tx, owner, id, false)
	if e != nil {
		return SchemaPreview{}, e
	}
	p, _, e := planSchema(ctx, tx, owner, c, in)
	if e != nil {
		return p, e
	}
	return p, tx.Commit()
}
func (s *Store) ApplySchema(ctx context.Context, owner uuid.UUID, id string, in SchemaChange) (Collection, error) {
	tx, e := s.begin(ctx, owner)
	if e != nil {
		return Collection{}, e
	}
	defer tx.Rollback()
	c, e := readCollection(ctx, tx, owner, id, true)
	if e != nil {
		return c, e
	}
	p, changes, e := planSchema(ctx, tx, owner, c, in)
	if e != nil {
		return c, e
	}
	if p.Digest != in.PreviewDigest || p.AffectedRows != in.AffectedCount {
		return c, model.ErrConflict
	}
	if len(p.BrokenViews) > 0 {
		return c, model.ErrInvalid
	}
	if p.RemovedValues > 0 && !in.Confirm {
		return c, model.ErrInvalid
	}
	c.SchemaRevision++
	raw, _ := json.Marshal(in.Fields)
	if _, e = tx.ExecContext(ctx, `INSERT INTO schemas(owner,collection_id,revision,fields) VALUES($1,$2,$3,$4)`, owner, id, c.SchemaRevision, raw); e != nil {
		return c, e
	}
	var delta int64
	for _, r := range changes {
		delta += int64(len(r.Raw) - r.OldSize)
	}
	if e = s.quota(ctx, tx, owner, delta); e != nil {
		return c, e
	}
	for _, r := range changes {
		if _, e = tx.ExecContext(ctx, `UPDATE records SET data=$4,logical_bytes=$5,revision=revision+1,schema_revision=$6,updated_at=clock_timestamp() WHERE owner=$1 AND collection_id=$2 AND id=$3`, owner, id, r.ID, r.Raw, len(r.Raw), c.SchemaRevision); e != nil {
			return c, e
		}
	}
	if _, e = tx.ExecContext(ctx, `UPDATE views SET revision=revision+1,schema_revision=CASE WHEN collection_id=$2 THEN $3 ELSE schema_revision END WHERE owner=$1 AND id IN (SELECT view_id FROM view_sources WHERE owner=$1 AND collection_id=$2)`, owner, id, c.SchemaRevision); e != nil {
		return c, e
	}
	if _, e = tx.ExecContext(ctx, `UPDATE collections SET revision=revision+1,schema_revision=$3,data_revision=data_revision+$4,updated_at=clock_timestamp() WHERE owner=$1 AND id=$2`, owner, id, c.SchemaRevision, len(changes)); e != nil {
		return c, e
	}
	if _, e = tx.ExecContext(ctx, `UPDATE ingest_grants SET status='stale',revision=revision+1 WHERE owner=$1 AND collection_id=$2 AND status IN ('active','paused','stale')`, owner, id); e != nil {
		return c, e
	}
	c.Fields = in.Fields
	c.Revision++
	if len(changes) > 0 {
		c.DataRevision += int64(len(changes))
	}
	if e = tx.Commit(); e != nil {
		return c, e
	}
	return c, nil
}
