// Package store serializes writes by owner usage and then collection, on one connection.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/transfer"
)

type Collection struct {
	ID             string        `json:"id"`
	Name           string        `json:"name"`
	Revision       int64         `json:"revision"`
	DataRevision   int64         `json:"data_revision"`
	SchemaRevision int64         `json:"schema_revision"`
	RowCount       int           `json:"row_count"`
	Fields         []model.Field `json:"fields"`
	Views          []View        `json:"views"`
}
type Record struct {
	ID             string            `json:"id"`
	Revision       int64             `json:"revision"`
	SchemaRevision int64             `json:"schema_revision"`
	Values         model.Values      `json:"values"`
	UpdatedAt      time.Time         `json:"updated_at"`
	JSONText       map[string]string `json:"json_text,omitempty"`
}
type View struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Revision       int64  `json:"revision"`
	SchemaRevision int64  `json:"schema_revision"`
	Query          Query  `json:"query"`
}
type Limits struct {
	MaxRows, MaxCollections, MaxJoins int
	MaxOwnerBytes                     int64
}

func DefaultLimits() Limits {
	return Limits{MaxJoins: model.DefaultMaxJoins, MaxRows: model.MaxRows, MaxCollections: model.MaxCollections, MaxOwnerBytes: model.MaxOwnerBytes}
}

type Store struct {
	db     *sql.DB
	limits Limits
}

func New(db *sql.DB, limits Limits) *Store { return &Store{db: db, limits: limits} }
func (s *Store) DB() *sql.DB               { return s.db }

type querier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readCollection(ctx context.Context, q querier, owner uuid.UUID, id string, lock bool) (Collection, error) {
	var c Collection
	var raw []byte
	if !model.ID(id) {
		return c, sql.ErrNoRows
	}
	stmt := `SELECT c.id,c.name,c.revision,c.data_revision,c.schema_revision,c.row_count,s.fields FROM collections c JOIN schemas s ON (s.owner,s.collection_id,s.revision)=(c.owner,c.id,c.schema_revision) WHERE c.owner=$1 AND c.id=$2`
	if lock {
		stmt += " FOR UPDATE OF c"
	}
	e := q.QueryRowContext(ctx, stmt, owner, id).Scan(&c.ID, &c.Name, &c.Revision, &c.DataRevision, &c.SchemaRevision, &c.RowCount, &raw)
	if e != nil {
		return c, e
	}
	e = model.Decode(raw, &c.Fields)
	return c, e
}
func readViews(ctx context.Context, q querier, owner uuid.UUID, id string) ([]View, error) {
	rows, e := q.QueryContext(ctx, `SELECT id,name,revision,schema_revision,definition FROM views WHERE owner=$1 AND collection_id=$2 AND joined IS NULL ORDER BY name,id`, owner, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []View{}
	for rows.Next() {
		var v View
		var raw []byte
		if e = rows.Scan(&v.ID, &v.Name, &v.Revision, &v.SchemaRevision, &raw); e != nil {
			return nil, e
		}
		if e = model.Decode(raw, &v.Query); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Store) Collection(ctx context.Context, owner uuid.UUID, id string) (Collection, error) {
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if e != nil {
		return Collection{}, e
	}
	defer tx.Rollback()
	c, e := readCollection(ctx, tx, owner, id, false)
	if e == nil {
		c.Views, e = readViews(ctx, tx, owner, id)
	}
	if e != nil {
		return c, e
	}
	return c, tx.Commit()
}
func (s *Store) Collections(ctx context.Context, owner uuid.UUID) ([]Collection, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT id,name,revision,data_revision,schema_revision,row_count FROM collections WHERE owner=$1 ORDER BY name,id`, owner)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Collection{}
	for rows.Next() {
		var c Collection
		if e = rows.Scan(&c.ID, &c.Name, &c.Revision, &c.DataRevision, &c.SchemaRevision, &c.RowCount); e != nil {
			return nil, e
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// All writes lock usage before collection, including deletes and metadata changes.
func (s *Store) begin(ctx context.Context, owner uuid.UUID) (*sql.Tx, error) {
	if owner == uuid.Nil {
		return nil, model.ErrInvalid
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	for _, stmt := range []string{`SET LOCAL statement_timeout='8s'`, `SET LOCAL lock_timeout='3s'`, `SET LOCAL idle_in_transaction_session_timeout='15s'`} {
		if _, e = tx.ExecContext(ctx, stmt); e != nil {
			tx.Rollback()
			return nil, e
		}
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO owner_usage(owner) VALUES($1) ON CONFLICT DO NOTHING`, owner); e == nil {
		var n int64
		e = tx.QueryRowContext(ctx, `SELECT logical_bytes FROM owner_usage WHERE owner=$1 FOR UPDATE`, owner).Scan(&n)
	}
	if e == nil {
		_, e = tx.ExecContext(ctx, `DELETE FROM receipts WHERE (owner,request_id) IN (SELECT owner,request_id FROM receipts WHERE owner=$1 AND expires_at <= clock_timestamp() ORDER BY expires_at LIMIT 100)`, owner)
	}
	if e != nil {
		tx.Rollback()
		return nil, e
	}
	return tx, nil
}
func (s *Store) quota(ctx context.Context, tx *sql.Tx, owner uuid.UUID, delta int64) error {
	var n int64
	e := tx.QueryRowContext(ctx, `SELECT logical_bytes FROM owner_usage WHERE owner=$1`, owner).Scan(&n)
	if e != nil {
		return e
	}
	if delta > 0 && delta > s.limits.MaxOwnerBytes-n {
		return model.ErrLimit
	}
	_, e = tx.ExecContext(ctx, `UPDATE owner_usage SET logical_bytes=logical_bytes+$2 WHERE owner=$1`, owner, delta)
	return e
}
func receipt(ctx context.Context, tx *sql.Tx, owner uuid.UUID, id, op, digest string, dst any) (bool, error) {
	if !model.ID(id) {
		return false, model.ErrInvalid
	}
	var operation, hash string
	var raw []byte
	e := tx.QueryRowContext(ctx, `SELECT operation,digest,result FROM receipts WHERE owner=$1 AND request_id=$2 AND expires_at > clock_timestamp()`, owner, id).Scan(&operation, &hash, &raw)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	if operation != op || hash != digest {
		return false, model.ErrConflict
	}
	return true, model.Decode(raw, dst)
}
func saveReceipt(ctx context.Context, tx *sql.Tx, owner uuid.UUID, id, op, digest string, result any) error {
	raw, _ := json.Marshal(result)
	_, e := tx.ExecContext(ctx, `INSERT INTO receipts(owner,request_id,operation,digest,result) VALUES($1,$2,$3,$4,$5) ON CONFLICT(owner,request_id) DO UPDATE SET operation=EXCLUDED.operation,digest=EXCLUDED.digest,result=EXCLUDED.result,expires_at=EXCLUDED.expires_at`, owner, id, op, digest, raw)
	return e
}

type Create struct {
	RequestID string        `json:"request_id"`
	Name      string        `json:"name"`
	Fields    []model.Field `json:"fields"`
}

func (s *Store) Create(ctx context.Context, owner uuid.UUID, in Create) (Collection, error) {
	return s.create(ctx, owner, in, nil, nil, "collection", model.Digest(in))
}

func (s *Store) create(ctx context.Context, owner uuid.UUID, in Create, reader *transfer.Reader, rows []model.Values, op, digest string) (Collection, error) {
	var c Collection
	if !model.Text(in.Name, 100, true) || strings.TrimSpace(in.Name) != in.Name {
		return c, model.ErrInvalid
	}
	if e := model.ValidateSchema(in.Fields); e != nil {
		return c, e
	}
	tx, e := s.begin(ctx, owner)
	if e != nil {
		return c, e
	}
	defer tx.Rollback()
	found, e := receipt(ctx, tx, owner, in.RequestID, op, digest, &c)
	if e != nil || found {
		return c, e
	}
	var n int
	if e = tx.QueryRowContext(ctx, `SELECT count(*) FROM collections WHERE owner=$1`, owner).Scan(&n); e != nil {
		return c, e
	}
	if n >= s.limits.MaxCollections {
		return c, model.ErrLimit
	}
	c = Collection{ID: uuid.NewString(), Name: in.Name, Revision: 1, DataRevision: 1, SchemaRevision: 1, Fields: in.Fields, Views: []View{}}
	raw, _ := json.Marshal(in.Fields)
	if _, e = tx.ExecContext(ctx, `INSERT INTO collections(owner,id,name) VALUES($1,$2,$3)`, owner, c.ID, c.Name); e != nil {
		return c, e
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO schemas(owner,collection_id,revision,fields) VALUES($1,$2,1,$3)`, owner, c.ID, raw); e != nil {
		return c, e
	}
	if len(rows) > 0 {
		result, err := s.appendFile(ctx, tx, owner, c, reader, rows)
		if err != nil {
			return c, err
		}
		c.RowCount = result.Count
		c.DataRevision += int64(result.Count)
	}
	if e = saveReceipt(ctx, tx, owner, in.RequestID, op, digest, c); e != nil {
		return c, e
	}
	return c, tx.Commit()
}

type Revisions struct {
	Revision       int64 `json:"revision"`
	SchemaRevision int64 `json:"schema_revision"`
	DataRevision   int64 `json:"data_revision"`
	Confirm        bool  `json:"confirm"`
}

func same(c Collection, r Revisions) bool {
	return c.Revision == r.Revision && c.SchemaRevision == r.SchemaRevision && c.DataRevision == r.DataRevision
}
func (s *Store) ChangeCollection(ctx context.Context, owner uuid.UUID, id string, r Revisions, name string, remove bool) (Collection, error) {
	var c Collection
	tx, e := s.begin(ctx, owner)
	if e != nil {
		return c, e
	}
	defer tx.Rollback()
	c, e = readCollection(ctx, tx, owner, id, true)
	if e != nil {
		return c, e
	}
	if !same(c, r) {
		return c, model.ErrConflict
	}
	if remove {
		deps, err := listRelational(ctx, tx, owner, id)
		if err != nil {
			return c, err
		}
		if len(deps) > 0 {
			return c, &DependencyError{deps}
		}
		if !r.Confirm {
			return c, model.ErrInvalid
		}
		var n int64
		if e = tx.QueryRowContext(ctx, `SELECT COALESCE(sum(logical_bytes),0) FROM records WHERE owner=$1 AND collection_id=$2`, owner, id).Scan(&n); e != nil {
			return c, e
		}
		if e = s.quota(ctx, tx, owner, -n); e != nil {
			return c, e
		}
		_, e = tx.ExecContext(ctx, `DELETE FROM collections WHERE owner=$1 AND id=$2`, owner, id)
	} else {
		if !model.Text(name, 100, true) || name != strings.TrimSpace(name) {
			return c, model.ErrInvalid
		}
		c.Name = name
		c.Revision++
		_, e = tx.ExecContext(ctx, `UPDATE collections SET name=$3,revision=revision+1,updated_at=clock_timestamp() WHERE owner=$1 AND id=$2`, owner, id, name)
	}
	if e != nil {
		return c, e
	}
	return c, tx.Commit()
}
func scanRecord(row interface{ Scan(...any) error }) (Record, error) {
	var r Record
	var raw []byte
	e := row.Scan(&r.ID, &r.Revision, &r.SchemaRevision, &raw, &r.UpdatedAt)
	if e == nil {
		e = model.Decode(raw, &r.Values)
		r.JSONText = map[string]string{}
		for id, v := range r.Values {
			switch v.(type) {
			case map[string]any, []any:
				b, _ := json.Marshal(v)
				r.JSONText[id] = string(b)
			}
		}
	}
	return r, e
}

const recordCols = `id,revision,schema_revision,data,updated_at`

func (s *Store) Record(ctx context.Context, owner uuid.UUID, cid, id string) (Record, error) {
	if !model.ID(cid) || !model.ID(id) {
		return Record{}, sql.ErrNoRows
	}
	return scanRecord(s.db.QueryRowContext(ctx, `SELECT `+recordCols+` FROM records WHERE owner=$1 AND collection_id=$2 AND id=$3`, owner, cid, id))
}

type Write struct {
	RequestID      string       `json:"request_id"`
	SchemaRevision int64        `json:"schema_revision"`
	Revision       int64        `json:"revision"`
	Values         model.Values `json:"values"`
}

func bump(ctx context.Context, tx *sql.Tx, owner uuid.UUID, id string, rows int) error {
	_, e := tx.ExecContext(ctx, `UPDATE collections SET data_revision=data_revision+1,row_count=row_count+$3,updated_at=clock_timestamp() WHERE owner=$1 AND id=$2`, owner, id, rows)
	return e
}
func (s *Store) insertRecord(ctx context.Context, tx *sql.Tx, owner uuid.UUID, c Collection, values model.Values) (Record, error) {
	if e := model.ValidateValues(c.Fields, values); e != nil {
		return Record{}, e
	}
	raw, _ := json.Marshal(values)
	if e := s.quota(ctx, tx, owner, int64(len(raw))); e != nil {
		return Record{}, e
	}
	return scanRecord(tx.QueryRowContext(ctx, `INSERT INTO records(owner,collection_id,id,schema_revision,data,logical_bytes) VALUES($1,$2,$3,$4,$5,$6) RETURNING `+recordCols, owner, c.ID, uuid.NewString(), c.SchemaRevision, raw, len(raw)))
}
func (s *Store) Write(ctx context.Context, owner uuid.UUID, cid, id string, in Write, remove bool) (Record, error) {
	var r Record
	tx, e := s.begin(ctx, owner)
	if e != nil {
		return r, e
	}
	defer tx.Rollback()
	c, e := readCollection(ctx, tx, owner, cid, true)
	if e != nil {
		return r, e
	}
	op := "record/" + cid
	digest := model.Digest(in)
	if id == "" {
		found, err := receipt(ctx, tx, owner, in.RequestID, op, digest, &r)
		if found || err != nil {
			return r, err
		}
	}
	if in.SchemaRevision != c.SchemaRevision {
		return r, model.ErrConflict
	}
	if id == "" {
		if c.RowCount >= s.limits.MaxRows {
			return r, model.ErrLimit
		}
		r, e = s.insertRecord(ctx, tx, owner, c, in.Values)
		if e != nil {
			return r, e
		}
		if e = bump(ctx, tx, owner, cid, 1); e != nil {
			return r, e
		}
		e = saveReceipt(ctx, tx, owner, in.RequestID, op, digest, r)
	} else {
		if !model.ID(id) {
			return r, sql.ErrNoRows
		}
		var oldSize int
		r, e = scanRecord(tx.QueryRowContext(ctx, `SELECT `+recordCols+` FROM records WHERE owner=$1 AND collection_id=$2 AND id=$3 FOR UPDATE`, owner, cid, id))
		if e != nil {
			return r, e
		}
		if r.Revision != in.Revision {
			return r, model.ErrConflict
		}
		if e = tx.QueryRowContext(ctx, `SELECT logical_bytes FROM records WHERE owner=$1 AND collection_id=$2 AND id=$3`, owner, cid, id).Scan(&oldSize); e != nil {
			return r, e
		}
		if remove {
			if e = s.quota(ctx, tx, owner, -int64(oldSize)); e != nil {
				return r, e
			}
			_, e = tx.ExecContext(ctx, `DELETE FROM records WHERE owner=$1 AND collection_id=$2 AND id=$3`, owner, cid, id)
			if e == nil {
				e = bump(ctx, tx, owner, cid, -1)
			}
		} else {
			if e = model.ValidateValues(c.Fields, in.Values); e != nil {
				return r, e
			}
			raw, _ := json.Marshal(in.Values)
			if e = s.quota(ctx, tx, owner, int64(len(raw)-oldSize)); e != nil {
				return r, e
			}
			r, e = scanRecord(tx.QueryRowContext(ctx, `UPDATE records SET data=$4,logical_bytes=$5,revision=revision+1,schema_revision=$6,updated_at=clock_timestamp() WHERE owner=$1 AND collection_id=$2 AND id=$3 RETURNING `+recordCols, owner, cid, id, raw, len(raw), c.SchemaRevision))
			if e == nil {
				e = bump(ctx, tx, owner, cid, 0)
			}
		}
	}
	if e != nil {
		return r, e
	}
	return r, tx.Commit()
}
