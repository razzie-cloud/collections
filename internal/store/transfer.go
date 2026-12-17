package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/transfer"
)

type Import struct {
	RequestID      string            `json:"request_id"`
	SchemaRevision int64             `json:"schema_revision"`
	PreviewBytes   int64             `json:"preview_bytes,omitempty"`
	FileDigest     string            `json:"file_digest"`
	Mapping        map[string]string `json:"mapping"`
	Format         string            `json:"format"`
}
type ImportResult struct {
	IDs   []string `json:"ids"`
	Count int      `json:"count"`
}

func (s *Store) Import(ctx context.Context, owner uuid.UUID, id string, in Import, raw []byte) (ImportResult, error) {
	return s.ImportFile(ctx, owner, id, in, bytes.NewReader(raw))
}

func (s *Store) MaxOwnerBytes() int64 { return s.limits.MaxOwnerBytes }

// Verify the reviewed prefix, but always bind the receipt to the entire upload.
func (s *Store) verifyFile(file io.ReadSeeker, n int64, digest string) (string, error) {
	if n < 0 || n > s.limits.MaxOwnerBytes {
		return "", model.ErrInvalid
	}
	h := sha256.New()
	if n > 0 {
		if _, e := io.CopyN(h, file, n); e != nil || hex.EncodeToString(h.Sum(nil)) != digest {
			return "", model.ErrConflict
		}
	}
	written, e := io.Copy(h, file)
	if e != nil {
		return "", e
	}
	if written > s.limits.MaxOwnerBytes-n {
		return "", model.ErrLimit
	}
	full := hex.EncodeToString(h.Sum(nil))
	if n == 0 && full != digest {
		return "", model.ErrConflict
	}
	_, e = file.Seek(0, io.SeekStart)
	return full, e
}

func (s *Store) ImportFile(ctx context.Context, owner uuid.UUID, id string, in Import, file io.ReadSeeker) (ImportResult, error) {
	var e error
	in.FileDigest, e = s.verifyFile(file, in.PreviewBytes, in.FileDigest)
	if e != nil {
		return ImportResult{}, e
	}
	var result ImportResult
	tx, e := s.begin(ctx, owner)
	if e != nil {
		return result, e
	}
	defer tx.Rollback()
	c, e := readCollection(ctx, tx, owner, id, true)
	if e != nil {
		return result, e
	}
	op := "import/" + id
	digest := model.Digest(in)
	found, e := receipt(ctx, tx, owner, in.RequestID, op, digest, &result)
	if found || e != nil {
		return result, e
	}
	if c.SchemaRevision != in.SchemaRevision {
		return result, model.ErrConflict
	}
	reader, e := transfer.Open(file, in.Format, c.Fields, in.Mapping, false)
	if e != nil {
		return result, e
	}
	result, e = s.appendFile(ctx, tx, owner, c, reader, nil)
	if e != nil {
		return result, e
	}
	if e = saveReceipt(ctx, tx, owner, in.RequestID, op, digest, result); e != nil {
		return result, e
	}
	return result, tx.Commit()
}

func (s *Store) appendFile(ctx context.Context, tx *sql.Tx, owner uuid.UUID, c Collection, reader *transfer.Reader, first []model.Values) (ImportResult, error) {
	var result ImportResult
	for {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if first == nil {
			rows, p, e := reader.Batch()
			if e == io.EOF {
				return result, nil
			}
			if e != nil {
				return result, e
			}
			if !p.Valid {
				return result, &p
			}
			first = rows
		}
		batch, e := s.appendRows(ctx, tx, owner, c, first)
		if e != nil {
			return result, e
		}
		result.IDs = append(result.IDs, batch.IDs...)
		result.Count += batch.Count
		c.RowCount += batch.Count
		first = nil
	}
}

func (s *Store) appendRows(ctx context.Context, tx *sql.Tx, owner uuid.UUID, c Collection, values []model.Values) (ImportResult, error) {
	var result ImportResult
	if len(values) > s.limits.MaxRows-c.RowCount {
		return result, model.ErrLimit
	}
	var stmt strings.Builder
	stmt.WriteString("INSERT INTO records(owner,collection_id,id,schema_revision,data,logical_bytes) VALUES ")
	args := []any{owner, c.ID, c.SchemaRevision}
	var total int64
	for i, v := range values {
		if e := model.ValidateValues(c.Fields, v); e != nil {
			return result, e
		}
		raw, e := json.Marshal(v)
		if e != nil {
			return result, e
		}
		id := uuid.NewString()
		result.IDs = append(result.IDs, id)
		if i > 0 {
			stmt.WriteByte(',')
		}
		n := len(args)
		fmt.Fprintf(&stmt, "($1,$2,$%d,$3,$%d,$%d)", n+1, n+2, n+3)
		args = append(args, id, raw, len(raw))
		total += int64(len(raw))
	}
	if e := s.quota(ctx, tx, owner, total); e != nil {
		return result, e
	}
	if _, e := tx.ExecContext(ctx, stmt.String(), args...); e != nil {
		return result, e
	}
	result.Count = len(result.IDs)
	// Each appended row counts as a data mutation for destructive previews.
	if _, e := tx.ExecContext(ctx, `UPDATE collections SET row_count=row_count+$3,data_revision=data_revision+$3,updated_at=clock_timestamp() WHERE owner=$1 AND id=$2`, owner, c.ID, result.Count); e != nil {
		return result, e
	}
	return result, nil
}

type CreateImport struct {
	PreviewBytes int64  `json:"preview_bytes,omitempty"`
	RequestID    string `json:"request_id"`
	Name         string `json:"name"`
	Format       string `json:"format"`
	FileDigest   string `json:"file_digest"`
}

func (s *Store) CreateFromFile(ctx context.Context, owner uuid.UUID, in CreateImport, raw []byte) (Collection, error) {
	return s.CreateFromUpload(ctx, owner, in, bytes.NewReader(raw))
}
func (s *Store) CreateFromUpload(ctx context.Context, owner uuid.UUID, in CreateImport, file io.ReadSeeker) (Collection, error) {
	var e error
	in.FileDigest, e = s.verifyFile(file, in.PreviewBytes, in.FileDigest)
	if e != nil {
		return Collection{}, e
	}
	reader, e := transfer.Open(file, in.Format, nil, nil, true)
	if e != nil {
		return Collection{}, e
	}
	rows, p, e := reader.Batch()
	if e != nil {
		return Collection{}, e
	}
	if !p.Valid {
		return Collection{}, &p
	}
	// Bind retries to the original input, independent of regenerated field IDs.
	return s.create(ctx, owner, Create{RequestID: in.RequestID, Name: in.Name, Fields: p.Fields}, reader, rows, "collection/import", model.Digest(in))
}

// Export holds a bounded repeatable-read snapshot and streams each row. Callers must
// discard incomplete downloads on error; Content-Length is intentionally absent.
func (s *Store) Export(ctx context.Context, owner uuid.UUID, id string, in QueryRequest, format string, w io.Writer) error {
	if format != "json" && format != "csv" {
		return model.ErrInvalid
	}
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `SET LOCAL statement_timeout='8s'`); e != nil {
		return e
	}
	c, e := readCollection(ctx, tx, owner, id, false)
	if e != nil {
		return e
	}
	stmt, args, e := querySQL(owner, c, in, false)
	if e != nil {
		return e
	}
	fields := []model.Field{}
	if len(in.Query.Columns) == 0 {
		fields = c.Fields
	} else {
		for _, id := range in.Query.Columns {
			f, _ := model.FieldByID(c.Fields, id)
			fields = append(fields, f)
		}
	}
	rows, e := tx.QueryContext(ctx, stmt, args...)
	if e != nil {
		return e
	}
	defer rows.Close()
	var cw *csv.Writer
	if format == "csv" {
		cw = csv.NewWriter(w)
		header := []string{}
		for _, f := range fields {
			header = append(header, transfer.CSVValue(model.Field{Type: "text"}, f.Label, true))
		}
		if e = cw.Write(header); e != nil {
			return e
		}
	} else {
		schema, _ := json.Marshal(fields)
		if _, e = io.WriteString(w, `{"schema":`+string(schema)+`,"records":[`); e != nil {
			return e
		}
	}
	count := 0
	var total int64
	for rows.Next() {
		r, e := scanRecord(rows)
		if e != nil {
			return e
		}
		count++
		raw, _ := json.Marshal(r.Values)
		total += int64(len(raw))
		if count > s.limits.MaxRows || total > s.limits.MaxOwnerBytes {
			return model.ErrLimit
		}
		if cw != nil {
			record := []string{}
			for _, f := range fields {
				v, ok := r.Values[f.ID]
				record = append(record, transfer.CSVValue(f, v, ok))
			}
			if e = cw.Write(record); e != nil {
				return e
			}
		} else {
			selected := model.Values{}
			for _, f := range fields {
				if v, ok := r.Values[f.ID]; ok {
					selected[f.ID] = v
				}
			}
			if count > 1 {
				if _, e = io.WriteString(w, ","); e != nil {
					return e
				}
			}
			raw, _ = json.Marshal(selected)
			if _, e = w.Write(raw); e != nil {
				return e
			}
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	if cw != nil {
		cw.Flush()
		if e = cw.Error(); e != nil {
			return e
		}
	} else {
		if _, e = io.WriteString(w, "]}\n"); e != nil {
			return e
		}
	}
	return tx.Commit()
}
