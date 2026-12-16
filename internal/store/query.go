package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/model"
)

type Filter struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value any    `json:"value,omitempty"`
}
type Sort struct {
	Field string `json:"field"`
	Desc  bool   `json:"desc"`
}
type Query struct {
	Columns []string `json:"columns"`
	Search  string   `json:"search"`
	Filters []Filter `json:"filters"`
	Sort    Sort     `json:"sort"`
}
type QueryRequest struct {
	SchemaRevision int64  `json:"schema_revision"`
	Query          Query  `json:"query"`
	Cursor         string `json:"cursor"`
}
type Page struct {
	Records        []Record `json:"records"`
	Next           string   `json:"next"`
	Columns        []string `json:"columns"`
	SchemaRevision int64    `json:"schema_revision"`
}
type cursor struct {
	Binding string `json:"binding"`
	ID      string `json:"id"`
	Value   any    `json:"value"`
}

func ValidateQuery(fields []model.Field, q Query) error {
	raw, _ := json.Marshal(q)
	if len(raw) > 16<<10 {
		return model.ErrLimit
	}
	if len(q.Columns) > 64 || len(q.Filters) > 16 || !model.Text(q.Search, 512, false) {
		return model.ErrInvalid
	}
	seen := map[string]bool{}
	for _, id := range q.Columns {
		if _, ok := model.FieldByID(fields, id); !ok || seen[id] {
			return model.ErrInvalid
		}
		seen[id] = true
	}
	if q.Sort.Field != "" {
		f, ok := model.FieldByID(fields, q.Sort.Field)
		if !ok || f.Type == "json" {
			return model.ErrInvalid
		}
	}
	for _, v := range q.Filters {
		f, ok := model.FieldByID(fields, v.Field)
		if !ok {
			return model.ErrInvalid
		}
		if v.Op == "missing" {
			if v.Value != nil {
				return model.ErrInvalid
			}
			continue
		}
		if v.Value == nil || !model.ValidateValue(f, v.Value) || f.Type == "json" {
			return model.ErrInvalid
		}
		switch v.Op {
		case "eq":
		case "contains":
			if f.Type != "text" {
				return model.ErrInvalid
			}
		case "lt", "lte", "gt", "gte":
			if f.Type != "number" && f.Type != "date" {
				return model.ErrInvalid
			}
		default:
			return model.ErrInvalid
		}
	}
	return nil
}
func likeLiteral(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

// Expressions and operators are exclusively server-chosen; all field IDs and values bind.
func querySQL(owner uuid.UUID, c Collection, in QueryRequest, paged bool, searchColumns ...[]string) (string, []any, error) {
	q := in.Query
	if e := ValidateQuery(c.Fields, q); e != nil {
		return "", nil, e
	}
	if in.SchemaRevision != c.SchemaRevision {
		return "", nil, model.ErrConflict
	}
	args := []any{owner, c.ID}
	bind := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	expr := func(f model.Field) string {
		x := "(data->>" + bind(f.ID) + ")"
		switch f.Type {
		case "number":
			x += "::numeric"
		case "date":
			x += "::date"
		case "boolean":
			x += "::boolean"
		}
		return x
	}
	where := []string{"owner=$1", "collection_id=$2"}
	if q.Search != "" {
		or := []string{}
		value := bind("%" + likeLiteral(q.Search) + "%")
		for _, f := range c.Fields {
			if f.Type == "text" {
				if len(searchColumns) > 0 {
					found := false
					for _, id := range searchColumns[0] {
						found = found || id == f.ID
					}
					if !found {
						continue
					}
				}
				or = append(or, "(data->>"+bind(f.ID)+") ILIKE "+value+` ESCAPE '\'`)
			}
		}
		if len(or) == 0 {
			where = append(where, "FALSE")
		} else {
			where = append(where, "("+strings.Join(or, " OR ")+")")
		}
	}
	for _, v := range q.Filters {
		f, _ := model.FieldByID(c.Fields, v.Field)
		x := expr(f)
		if v.Op == "missing" {
			where = append(where, x+" IS NULL")
			continue
		}
		ops := map[string]string{"eq": "=", "lt": "<", "lte": "<=", "gt": ">", "gte": ">="}
		if v.Op == "contains" {
			where = append(where, x+" ILIKE "+bind("%"+likeLiteral(v.Value.(string))+"%")+` ESCAPE '\'`)
		} else {
			where = append(where, x+ops[v.Op]+bind(v.Value))
		}
	}
	order := "updated_at"
	desc := true
	if q.Sort.Field != "" {
		f, _ := model.FieldByID(c.Fields, q.Sort.Field)
		order = expr(f)
		desc = q.Sort.Desc
	}
	direction, cmp := "ASC", ">"
	if desc {
		direction, cmp = "DESC", "<"
	}
	binding := model.Digest(struct {
		Owner      uuid.UUID
		Collection string
		Revision   int64
		Query      Query
	}{owner, c.ID, c.SchemaRevision, q})
	if in.Cursor != "" {
		if !paged || len(in.Cursor) > 128<<10 {
			return "", nil, model.ErrInvalid
		}
		raw, e := base64.RawURLEncoding.DecodeString(in.Cursor)
		if e != nil {
			return "", nil, model.ErrInvalid
		}
		var cur cursor
		if model.Decode(raw, &cur) != nil || cur.Binding != binding || !model.ID(cur.ID) {
			return "", nil, model.ErrInvalid
		}
		if q.Sort.Field != "" {
			f, _ := model.FieldByID(c.Fields, q.Sort.Field)
			f.Required = false
			if !model.ValidateValue(f, cur.Value) {
				return "", nil, model.ErrInvalid
			}
		} else {
			v, ok := cur.Value.(string)
			if !ok {
				return "", nil, model.ErrInvalid
			}
			if _, e = time.Parse(time.RFC3339Nano, v); e != nil {
				return "", nil, model.ErrInvalid
			}
		}
		id := bind(cur.ID)
		if cur.Value == nil {
			where = append(where, "("+order+" IS NULL AND id"+cmp+id+")")
		} else {
			value := bind(cur.Value)
			where = append(where, "("+order+" IS NULL OR "+order+cmp+value+" OR ("+order+"="+value+" AND id"+cmp+id+"))")
		}
	}
	sql := `SELECT ` + recordCols + ` FROM records WHERE ` + strings.Join(where, " AND ") + " ORDER BY " + order + " " + direction + " NULLS LAST,id " + direction
	if paged {
		sql += " LIMIT 51"
	}
	return sql, args, nil
}
func (s *Store) Query(ctx context.Context, owner uuid.UUID, id string, in QueryRequest) (Page, error) {
	out := Page{Records: []Record{}}
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `SET LOCAL statement_timeout='5s'`); e != nil {
		return out, e
	}
	c, e := readCollection(ctx, tx, owner, id, false)
	if e != nil {
		return out, e
	}
	stmt, args, e := querySQL(owner, c, in, true)
	if e != nil {
		return out, e
	}
	rows, e := tx.QueryContext(ctx, stmt, args...)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		r, e := scanRecord(rows)
		if e != nil {
			return out, e
		}
		out.Records = append(out.Records, r)
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	if len(out.Records) > 50 {
		out.Records = out.Records[:50]
		last := out.Records[49]
		var value any = last.UpdatedAt.Format(time.RFC3339Nano)
		if in.Query.Sort.Field != "" {
			value = last.Values[in.Query.Sort.Field]
		}
		binding := model.Digest(struct {
			Owner      uuid.UUID
			Collection string
			Revision   int64
			Query      Query
		}{owner, c.ID, c.SchemaRevision, in.Query})
		raw, _ := json.Marshal(cursor{binding, last.ID, value})
		out.Next = base64.RawURLEncoding.EncodeToString(raw)
	}
	out.SchemaRevision = c.SchemaRevision
	out.Columns = append([]string{}, in.Query.Columns...)
	if len(out.Columns) == 0 {
		for _, f := range c.Fields {
			out.Columns = append(out.Columns, f.ID)
		}
	}
	// Only selected fields leave the query boundary.
	for i := range out.Records {
		values := model.Values{}
		for _, id := range out.Columns {
			if v, ok := out.Records[i].Values[id]; ok {
				values[id] = v
			}
		}
		out.Records[i].Values = values
		for id := range out.Records[i].JSONText {
			found := false
			for _, col := range out.Columns {
				found = found || col == id
			}
			if !found {
				delete(out.Records[i].JSONText, id)
			}
		}
	}
	return out, tx.Commit()
}

type ViewWrite struct {
	Name           string `json:"name"`
	Revision       int64  `json:"revision"`
	SchemaRevision int64  `json:"schema_revision"`
	Query          Query  `json:"query"`
}

func (s *Store) SaveView(ctx context.Context, owner uuid.UUID, cid, id string, in ViewWrite, remove bool) (View, error) {
	var v View
	tx, e := s.begin(ctx, owner)
	if e != nil {
		return v, e
	}
	defer tx.Rollback()
	c, e := readCollection(ctx, tx, owner, cid, true)
	if e != nil {
		return v, e
	}
	if in.SchemaRevision != c.SchemaRevision {
		return v, model.ErrConflict
	}
	if id != "" {
		if !model.ID(id) {
			return v, sql.ErrNoRows
		}
		if e = tx.QueryRowContext(ctx, `SELECT revision FROM views WHERE owner=$1 AND collection_id=$2 AND id=$3 AND joined IS NULL FOR UPDATE`, owner, cid, id).Scan(&v.Revision); e != nil {
			return v, e
		}
		if v.Revision != in.Revision {
			return v, model.ErrConflict
		}
	}
	if remove {
		_, e = tx.ExecContext(ctx, `DELETE FROM views WHERE owner=$1 AND collection_id=$2 AND id=$3`, owner, cid, id)
	} else {
		if !model.Text(in.Name, 100, true) || strings.TrimSpace(in.Name) != in.Name {
			return v, model.ErrInvalid
		}
		if e = ValidateQuery(c.Fields, in.Query); e != nil {
			return v, e
		}
		if id == "" {
			var count int
			if e = tx.QueryRowContext(ctx, `SELECT count(*) FROM views WHERE owner=$1 AND collection_id=$2`, owner, cid).Scan(&count); e != nil {
				return v, e
			}
			if count >= model.MaxViews {
				return v, model.ErrLimit
			}
			if e = tx.QueryRowContext(ctx, `SELECT count(*) FROM views WHERE owner=$1`, owner).Scan(&count); e != nil {
				return v, e
			}
			if count >= 256 {
				return v, model.ErrLimit
			}
			id = uuid.NewString()
		}
		v = View{ID: id, Name: in.Name, Revision: v.Revision + 1, SchemaRevision: c.SchemaRevision, Query: in.Query}
		raw, _ := json.Marshal(in.Query)
		_, e = tx.ExecContext(ctx, `INSERT INTO views(owner,collection_id,id,name,revision,schema_revision,definition) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(owner,collection_id,id) DO UPDATE SET name=EXCLUDED.name,revision=EXCLUDED.revision,schema_revision=EXCLUDED.schema_revision,definition=EXCLUDED.definition`, owner, cid, id, v.Name, v.Revision, c.SchemaRevision, raw)
	}
	if e == nil && !remove {
		_, e = tx.ExecContext(ctx, `INSERT INTO view_sources VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, owner, id, cid)
	}
	// View changes invalidate reviewed schema dependencies and collection deletion.
	if e == nil {
		_, e = tx.ExecContext(ctx, `UPDATE collections SET revision=revision+1 WHERE owner=$1 AND id=$2`, owner, cid)
	}
	if e != nil {
		return v, e
	}
	return v, tx.Commit()
}
