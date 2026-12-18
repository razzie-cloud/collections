package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/transfer"
)

type Join struct {
	Type       string `json:"type"`
	Collection string `json:"collection"`
	Left       string `json:"left"`
	Right      string `json:"right"`
}
type ViewColumn struct {
	Field string `json:"field"`
	Label string `json:"label"`
}
type Definition struct {
	Primary string       `json:"primary"`
	Joins   []Join       `json:"joins"`
	Columns []ViewColumn `json:"columns"`
	Query   Query        `json:"query"`
}
type RelationalView struct {
	ID         string           `json:"id"`
	Name       string           `json:"name"`
	Revision   int64            `json:"revision"`
	Definition Definition       `json:"definition"`
	Schemas    map[string]int64 `json:"schemas"`
	Sources    []Collection     `json:"sources"`
}
type ViewInput struct {
	ViewID     string           `json:"view_id,omitempty"`
	Name       string           `json:"name"`
	Revision   int64            `json:"revision"`
	Definition Definition       `json:"definition"`
	Schemas    map[string]int64 `json:"schemas"`
}
type ViewResult struct {
	Records []Record            `json:"records"`
	Fields  []model.Field       `json:"fields"`
	Next    string              `json:"next"`
	Count   int                 `json:"count"`
	Sources map[string][]string `json:"sources"`
}
type DependencyError struct{ Views []RelationalView }

func (*DependencyError) Error() string { return "Collection is referenced by views." }

func sourceIDs(d Definition) []string {
	ids := []string{d.Primary}
	for _, j := range d.Joins {
		ids = append(ids, j.Collection)
	}
	return ids
}
func relational(ctx context.Context, q querier, owner uuid.UUID, id string) (RelationalView, error) {
	var v RelationalView
	var cid string
	var raw, legacy []byte
	if !model.ID(id) {
		return v, sql.ErrNoRows
	}
	e := q.QueryRowContext(ctx, `SELECT id,name,revision,collection_id,joined,definition FROM views WHERE owner=$1 AND id=$2`, owner, id).Scan(&v.ID, &v.Name, &v.Revision, &cid, &raw, &legacy)
	if e != nil {
		return v, e
	}
	if len(raw) > 0 {
		e = model.Decode(raw, &v.Definition)
	} else {
		c, err := readCollection(ctx, q, owner, cid, false)
		if err != nil {
			return v, err
		}
		var old Query
		if e = model.Decode(legacy, &old); e != nil {
			return v, e
		}
		qualify := func(id string) string {
			if id == "" {
				return ""
			}
			return cid + "." + id
		}
		cols := old.Columns
		if len(cols) == 0 {
			for _, f := range c.Fields {
				cols = append(cols, f.ID)
			}
		}
		v.Definition.Primary = cid
		for _, id := range cols {
			f, _ := model.FieldByID(c.Fields, id)
			v.Definition.Columns = append(v.Definition.Columns, ViewColumn{qualify(id), f.Label})
		}
		old.Columns = nil
		old.Sort.Field = qualify(old.Sort.Field)
		for i := range old.Filters {
			old.Filters[i].Field = qualify(old.Filters[i].Field)
		}
		v.Definition.Query = old
	}
	if e != nil {
		return v, e
	}
	v.Schemas = map[string]int64{}
	for _, cid := range sourceIDs(v.Definition) {
		c, err := readCollection(ctx, q, owner, cid, false)
		if err != nil {
			return v, err
		}
		v.Sources = append(v.Sources, c)
		v.Schemas[cid] = c.SchemaRevision
	}
	return v, nil
}
func listRelational(ctx context.Context, q querier, owner uuid.UUID, cid string) ([]RelationalView, error) {
	stmt := `SELECT id FROM views WHERE owner=$1 ORDER BY name,id`
	args := []any{owner}
	if cid != "" {
		stmt = `SELECT view_id FROM view_sources WHERE owner=$1 AND collection_id=$2 ORDER BY view_id`
		args = append(args, cid)
	}
	rows, e := q.QueryContext(ctx, stmt, args...)
	if e != nil {
		return nil, e
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return nil, e
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	out := []RelationalView{}
	for _, id := range ids {
		v, e := relational(ctx, q, owner, id)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}
func (s *Store) RelationalViews(ctx context.Context, owner uuid.UUID) ([]RelationalView, error) {
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	out, e := listRelational(ctx, tx, owner, "")
	if e != nil {
		return nil, e
	}
	return out, tx.Commit()
}
func (s *Store) RelationalView(ctx context.Context, owner uuid.UUID, id string) (RelationalView, error) {
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if e != nil {
		return RelationalView{}, e
	}
	defer tx.Rollback()
	v, e := relational(ctx, tx, owner, id)
	if e != nil {
		return v, e
	}
	return v, tx.Commit()
}
func (s *Store) MaxJoins() int { return s.limits.MaxJoins }

// Preserve existing joins after a limit reduction, including a shorter prefix.
func retainedJoins(d, old Definition) bool {
	return old.Primary == d.Primary && len(d.Joins) <= len(old.Joins) && slices.Equal(d.Joins, old.Joins[:len(d.Joins)])
}
func validViewShape(d Definition) bool {
	raw, e := json.Marshal(d)
	return e == nil && len(raw) <= 32<<10 && len(d.Joins) <= model.MaxViewJoins && len(d.Columns) > 0 && len(d.Columns) <= 64 && len(d.Query.Columns) == 0
}
func resolve(d Definition, cs []Collection) (Collection, error) {
	c := Collection{ID: d.Primary, SchemaRevision: 1}
	if !validViewShape(d) {
		return c, model.ErrInvalid
	}
	seen := map[string]bool{}
	fields := map[string]model.Field{}
	for _, s := range cs {
		if seen[s.ID] {
			return c, model.ErrInvalid
		}
		seen[s.ID] = true
		for _, f := range s.Fields {
			f.ID = s.ID + "." + f.ID
			f.Label = s.Name + " · " + f.Label
			fields[f.ID] = f
			c.Fields = append(c.Fields, f)
		}
	}
	available := map[string]bool{d.Primary: true}
	for _, j := range d.Joins {
		left, lok := fields[j.Left]
		right, rok := fields[j.Right]
		if (j.Type != "left" && j.Type != "inner") || !lok || !rok || !available[strings.Split(j.Left, ".")[0]] || strings.Split(j.Right, ".")[0] != j.Collection || available[j.Collection] || left.Type != right.Type || left.Type == "json" || left.Type == "enum" {
			return c, model.ErrInvalid
		}
		available[j.Collection] = true
	}
	labels := map[string]bool{}
	used := map[string]bool{}
	for _, col := range d.Columns {
		if _, ok := fields[col.Field]; !ok || used[col.Field] || !model.Text(col.Label, 100, true) || strings.TrimSpace(col.Label) != col.Label || labels[col.Label] {
			return c, model.ErrInvalid
		}
		used[col.Field] = true
		labels[col.Label] = true
	}
	return c, ValidateQuery(c.Fields, d.Query)
}
func (s *Store) WriteRelational(ctx context.Context, owner uuid.UUID, id string, in ViewInput, remove bool) (RelationalView, error) {
	var out RelationalView
	if !remove && !validViewShape(in.Definition) {
		return out, model.ErrInvalid
	}
	tx, e := s.begin(ctx, owner)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	var old RelationalView
	if id != "" {
		old, e = relational(ctx, tx, owner, id)
		if e != nil {
			return out, e
		}
		if old.Revision != in.Revision {
			return out, model.ErrConflict
		}
	}
	if !remove && len(in.Definition.Joins) > s.MaxJoins() && !retainedJoins(in.Definition, old.Definition) {
		return out, model.ErrLimit
	}
	ids := sourceIDs(in.Definition)
	if remove {
		ids = sourceIDs(old.Definition)
	}
	all := append(append([]string{}, ids...), sourceIDs(old.Definition)...)
	sort.Strings(all)
	last := ""
	cs := []Collection{}
	for _, cid := range all {
		if cid == "" || cid == last {
			continue
		}
		last = cid
		c, err := readCollection(ctx, tx, owner, cid, true)
		if err != nil {
			return out, err
		}
		if !remove {
			for _, s := range ids {
				if s == cid {
					if in.Schemas[cid] != c.SchemaRevision {
						return out, model.ErrConflict
					}
					cs = append(cs, c)
					break
				}
			}
		}
	}
	if remove {
		_, e = tx.ExecContext(ctx, `DELETE FROM views WHERE owner=$1 AND id=$2`, owner, id)
	} else {
		if !model.Text(in.Name, 100, true) || in.Name != strings.TrimSpace(in.Name) {
			return out, model.ErrInvalid
		}
		if _, e = resolve(in.Definition, cs); e != nil {
			return out, e
		}
		if id == "" {
			var n int
			e = tx.QueryRowContext(ctx, `SELECT count(*) FROM views WHERE owner=$1`, owner).Scan(&n)
			if e != nil {
				return out, e
			}
			if n >= 256 {
				return out, model.ErrLimit
			}
			id = uuid.NewString()
		}
		raw, _ := json.Marshal(in.Definition)
		_, e = tx.ExecContext(ctx, `INSERT INTO views(owner,collection_id,id,name,revision,schema_revision,definition,joined) VALUES($1,$2,$3,$4,1,$5,'{}',$6) ON CONFLICT(owner,id) DO UPDATE SET collection_id=EXCLUDED.collection_id,name=EXCLUDED.name,revision=views.revision+1,schema_revision=EXCLUDED.schema_revision,joined=EXCLUDED.joined`, owner, in.Definition.Primary, id, in.Name, in.Schemas[in.Definition.Primary], raw)
		if e != nil {
			return out, e
		}
		if _, e = tx.ExecContext(ctx, `DELETE FROM view_sources WHERE owner=$1 AND view_id=$2`, owner, id); e != nil {
			return out, e
		}
		for _, cid := range ids {
			if _, e = tx.ExecContext(ctx, `INSERT INTO view_sources VALUES($1,$2,$3)`, owner, id, cid); e != nil {
				return out, e
			}
		}
	}
	if e != nil {
		return out, e
	}
	last = ""
	for _, cid := range all {
		if cid == "" || cid == last {
			continue
		}
		last = cid
		if _, e = tx.ExecContext(ctx, `UPDATE collections SET revision=revision+1 WHERE owner=$1 AND id=$2`, owner, cid); e != nil {
			return out, e
		}
	}
	if !remove {
		out, e = relational(ctx, tx, owner, id)
		if e != nil {
			return out, e
		}
	}
	return out, tx.Commit()
}

// Every source alias is generated by the server and scoped by owner and collection.
// Casts follow the same fixed type mapping as ordinary collection queries.
func joinedSQL(owner uuid.UUID, d Definition, c Collection) (string, []any, error) {
	args := []any{owner, d.Primary}
	bind := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	aliases := map[string]string{d.Primary: "r0"}
	expression := func(key string, typed bool) string {
		parts := strings.Split(key, ".")
		f, _ := model.FieldByID(c.Fields, key)
		op := "->"
		if typed {
			op = "->>"
		}
		x := aliases[parts[0]] + ".data" + op + bind(parts[1])
		if typed {
			switch f.Type {
			case "number":
				x = "(" + x + ")::numeric"
			case "date":
				x = "(" + x + ")::date"
			case "boolean":
				x = "(" + x + ")::boolean"
			}
		}
		return "(" + x + ")"
	}
	from := "records r0"
	ids := []string{"r0.id::text"}
	for i, j := range d.Joins {
		alias := fmt.Sprintf("r%d", i+1)
		aliases[j.Collection] = alias
		kind := "LEFT"
		if j.Type == "inner" {
			kind = "INNER"
		}
		from += " " + kind + " JOIN records " + alias + " ON " + alias + ".owner=$1 AND " + alias + ".collection_id=" + bind(j.Collection) + " AND " + expression(j.Left, true) + "=" + expression(j.Right, true)
		ids = append(ids, "COALESCE("+alias+".id::text,'')")
	}
	chunks := []string{}
	pairs := []string{}
	needed := map[string]bool{d.Query.Sort.Field: true}
	for _, col := range d.Columns {
		needed[col.Field] = true
	}
	for _, filter := range d.Query.Filters {
		needed[filter.Field] = true
	}
	for _, f := range c.Fields {
		if !needed[f.ID] {
			continue
		}
		pairs = append(pairs, bind(f.ID)+"::text", expression(f.ID, false))
		if len(pairs) == 80 {
			chunks = append(chunks, "jsonb_build_object("+strings.Join(pairs, ",")+")")
			pairs = nil
		}
	}
	if len(pairs) > 0 {
		chunks = append(chunks, "jsonb_build_object("+strings.Join(pairs, ",")+")")
	}
	tuple := "concat_ws(','," + strings.Join(ids, ",") + ")"
	sql := "WITH joined_records AS MATERIALIZED (SELECT r0.owner,r0.collection_id," + tuple + " AS id,r0.revision,1::bigint AS schema_revision," + strings.Join(chunks, "||") + " AS data,r0.updated_at FROM " + from + " WHERE r0.owner=$1 AND r0.collection_id=$2 LIMIT 10001) "
	// querySQL supplies validated typed filters and ordering. Shift its placeholders.
	in := QueryRequest{SchemaRevision: 1, Query: d.Query}
	for _, col := range d.Columns {
		in.Query.Columns = append(in.Query.Columns, col.Field)
	}
	stmt, rest, e := querySQL(owner, c, in, false, in.Query.Columns)
	if e != nil {
		return "", nil, e
	}
	for i := len(rest); i > 0; i-- {
		stmt = strings.ReplaceAll(stmt, fmt.Sprintf("$%d", i), fmt.Sprintf("@%d@", i+len(args)))
	}
	for i := len(rest); i > 0; i-- {
		stmt = strings.ReplaceAll(stmt, fmt.Sprintf("@%d@", i+len(args)), fmt.Sprintf("$%d", i+len(args)))
	}
	// On overflow let all 10,001 rows through so the window count signals
	// the limit even when filters would hide every row. The CTE runs once.
	stmt = strings.Replace(stmt, " FROM records WHERE ", " FROM joined_records WHERE (SELECT count(*) FROM joined_records)>10000 OR ", 1)
	stmt = strings.Replace(stmt, "SELECT "+recordCols, "SELECT "+recordCols+",count(*) OVER()", 1)
	return sql + stmt, append(args, rest...), nil
}

type viewCursor struct {
	Binding string
	Offset  int
}

func (s *Store) QueryRelational(ctx context.Context, owner uuid.UUID, in ViewInput, cursorText string) (ViewResult, error) {
	out := ViewResult{Records: []Record{}, Sources: map[string][]string{}}
	if !validViewShape(in.Definition) {
		return out, model.ErrInvalid
	}
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `SET LOCAL statement_timeout='5s'`); e != nil {
		return out, e
	}
	if len(in.Definition.Joins) > s.MaxJoins() {
		if !model.ID(in.ViewID) {
			return out, model.ErrLimit
		}
		saved, err := relational(ctx, tx, owner, in.ViewID)
		if err != nil {
			return out, err
		}
		if !retainedJoins(in.Definition, saved.Definition) {
			return out, model.ErrLimit
		}
	}
	cs := []Collection{}
	for _, cid := range sourceIDs(in.Definition) {
		c, e := readCollection(ctx, tx, owner, cid, false)
		if e != nil {
			return out, e
		}
		if in.Schemas[cid] != c.SchemaRevision {
			return out, model.ErrConflict
		}
		cs = append(cs, c)
	}
	c, e := resolve(in.Definition, cs)
	if e != nil {
		return out, e
	}
	binding := model.Digest(struct {
		Owner      uuid.UUID
		Definition Definition
		Sources    []Collection
	}{owner, in.Definition, cs})
	cur := viewCursor{Binding: binding}
	if cursorText != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursorText)
		if err != nil || len(raw) > 4096 || model.Decode(raw, &cur) != nil || cur.Binding != binding || cur.Offset < 0 || cur.Offset > 10000 {
			return out, model.ErrConflict
		}
	}
	stmt, args, e := joinedSQL(owner, in.Definition, c)
	if e != nil {
		return out, e
	}
	// Fresh imports may have no statistics. Avoid quadratic nested loops on
	// unindexed JSON expressions, even when the planner expects one row.
	if len(in.Definition.Joins) > 0 {
		if _, e = tx.ExecContext(ctx, "SET LOCAL enable_nestloop = off"); e != nil {
			return out, e
		}
	}
	var n int
	rows, e := tx.QueryContext(ctx, stmt+" LIMIT 51 OFFSET "+fmt.Sprint(cur.Offset), args...)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		var r Record
		var raw []byte
		if e = rows.Scan(&r.ID, &r.Revision, &r.SchemaRevision, &raw, &r.UpdatedAt, &n); e != nil {
			return out, e
		}
		if n > 10000 {
			return out, model.ErrLimit
		}
		if e = model.Decode(raw, &r.Values); e != nil {
			return out, e
		}
		selected := model.Values{}
		r.JSONText = map[string]string{}
		for _, col := range in.Definition.Columns {
			f, _ := model.FieldByID(c.Fields, col.Field)
			if v, ok := r.Values[col.Field]; ok {
				selected[col.Field] = v
				if f.Type == "json" {
					r.JSONText[col.Field] = model.Display(f, v)
				}
			}
		}
		r.Values = selected
		out.Sources[r.ID] = strings.Split(r.ID, ",")
		out.Records = append(out.Records, r)
		out.Count = n
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	if len(out.Records) > 50 {
		delete(out.Sources, out.Records[50].ID)
		out.Records = out.Records[:50]
		cur.Offset += 50
		raw, _ := json.Marshal(cur)
		out.Next = base64.RawURLEncoding.EncodeToString(raw)
	}
	for _, col := range in.Definition.Columns {
		f, _ := model.FieldByID(c.Fields, col.Field)
		f.Label = col.Label
		out.Fields = append(out.Fields, f)
	}
	return out, tx.Commit()
}
func (s *Store) ExportRelational(ctx context.Context, owner uuid.UUID, in ViewInput, format string, w io.Writer) error {
	if format != "csv" && format != "json" {
		return model.ErrInvalid
	}
	// Buffer before sending so timeout, revision and size errors never produce a partial export.
	all := []Record{}
	var fields []model.Field
	cursor := ""
	binding := ""
	totalBytes := 0
	for {
		p, e := s.QueryRelational(ctx, owner, in, cursor)
		if e != nil {
			return e
		}
		fields = p.Fields
		all = append(all, p.Records...)
		cursor = p.Next
		for _, r := range p.Records {
			raw, _ := json.Marshal(r.Values)
			totalBytes += len(raw)
		}
		if totalBytes > 8<<20 {
			return model.ErrLimit
		}
		if cursor == "" {
			break
		}
		if cursor == binding {
			return model.ErrConflict
		}
		binding = cursor
	}
	if format == "json" {
		exportFields := append([]model.Field{}, fields...)
		records := make([]model.Values, 0, len(all))
		// Export a standalone collection schema. Qualified source keys are not field UUIDs,
		// and a left join can introduce nulls even for required source fields.
		for i := range exportFields {
			exportFields[i].ID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(fields[i].ID)).String()
			exportFields[i].Required = false
		}
		for _, r := range all {
			values := model.Values{}
			for i, f := range fields {
				if v, ok := r.Values[f.ID]; ok {
					values[exportFields[i].ID] = v
				}
			}
			records = append(records, values)
		}
		return json.NewEncoder(w).Encode(struct {
			Schema  []model.Field  `json:"schema"`
			Records []model.Values `json:"records"`
		}{exportFields, records})
	}
	cw := csv.NewWriter(w)
	header := []string{}
	for _, f := range fields {
		header = append(header, transfer.CSVValue(model.Field{Type: "text"}, f.Label, true))
	}
	if e := cw.Write(header); e != nil {
		return e
	}
	for _, r := range all {
		row := []string{}
		for _, f := range fields {
			v, ok := r.Values[f.ID]
			row = append(row, transfer.CSVValue(f, v, ok))
		}
		if e := cw.Write(row); e != nil {
			return e
		}
	}
	cw.Flush()
	return cw.Error()
}
