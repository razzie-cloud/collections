// Package transfer uses standard CSV/JSON codecs with explicit unset semantics.
package transfer

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/razzie-cloud/collections/internal/model"
)

const SampleRows = 10
const BatchSize = 128
const Unset = `\N`
const Null = `\0`

type rowFailure struct{ row int }

func (e rowFailure) Error() string { return "invalid JSON row" }

type RowError struct {
	Row    int               `json:"row"`
	Fields model.FieldErrors `json:"fields"`
}
type Preview struct {
	Fields     []model.Field  `json:"fields,omitempty"`
	Keys       []string       `json:"keys"`
	FileDigest string         `json:"file_digest"`
	Rows       int            `json:"rows"`
	Errors     []RowError     `json:"errors"`
	Sample     []model.Values `json:"sample"`
	Valid      bool           `json:"valid"`
}

func (p *Preview) Error() string { return "invalid import rows" }

type Envelope struct {
	Schema  []model.Field  `json:"schema"`
	Records []model.Values `json:"records"`
}

func FileDigest(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }
func Parse(raw []byte, format string, fields []model.Field, mapping map[string]string) ([]model.Values, Preview, error) {
	return parse(raw, format, fields, mapping, false)
}

// Reader holds the input cursor and the mapping inferred from the first batch.
type Reader struct {
	csv                   *csv.Reader
	json                  *json.Decoder
	limit                 *io.LimitedReader
	headers               []string
	fields, old           []model.Field
	mapping               map[string]string
	envelope, infer, done bool
	count                 int
}

func Open(input io.Reader, format string, fields []model.Field, mapping map[string]string, infer bool) (*Reader, error) {
	r := &Reader{fields: fields, mapping: mapping, infer: infer}
	// Bound read-ahead even for an unterminated quoted field or JSON object.
	r.limit = &io.LimitedReader{R: input, N: 2 << 20}
	b := bufio.NewReader(r.limit)
	if prefix, _ := b.Peek(3); bytes.Equal(prefix, []byte{0xef, 0xbb, 0xbf}) {
		b.Discard(3)
	}
	switch format {
	case "csv":
		r.csv = csv.NewReader(b)
		var err error
		r.headers, err = r.csv.Read()
		if err != nil || len(r.headers) > 64 {
			return nil, model.ErrInvalid
		}
		seen := map[string]bool{}
		for _, h := range r.headers {
			if h == "" || seen[h] || !utf8.ValidString(h) {
				return nil, model.ErrInvalid
			}
			seen[h] = true
		}
	case "json":
		d := json.NewDecoder(b)
		r.json = d
		d.UseNumber()
		tok, err := d.Token()
		if tok == json.Delim('{') {
			r.envelope = true
			key, _ := d.Token()
			if key == "schema" {
				var raw json.RawMessage
				if d.Decode(&raw) != nil || len(raw) > model.MaxSchema || model.Decode(raw, &r.old) != nil || model.ValidateSchema(r.old) != nil {
					return nil, model.ErrInvalid
				}
				key, _ = d.Token()
			}
			if key != "records" {
				return nil, model.ErrInvalid
			}
			tok, err = d.Token()
		}
		if err != nil || tok != json.Delim('[') {
			return nil, model.ErrInvalid
		}
	default:
		return nil, model.ErrInvalid
	}
	return r, nil
}

func (r *Reader) next() (model.Values, error) {
	r.limit.N = 2 << 20
	if r.csv != nil {
		row, err := r.csv.Read()
		if r.limit.N == 0 {
			return nil, model.ErrLimit
		}
		if err != nil {
			return nil, err
		}
		v := model.Values{}
		for i, k := range r.headers {
			if !utf8.ValidString(row[i]) {
				return nil, model.ErrInvalid
			}
			v[k] = row[i]
		}
		return v, nil
	}
	d := r.json
	if !d.More() {
		if tok, e := d.Token(); e != nil || tok != json.Delim(']') {
			return nil, model.ErrInvalid
		}
		if r.envelope {
			if tok, e := d.Token(); e != nil || tok != json.Delim('}') {
				return nil, model.ErrInvalid
			}
		}
		if _, e := d.Token(); e != io.EOF || r.limit.N == 0 {
			return nil, model.ErrInvalid
		}
		return nil, io.EOF
	}
	var raw json.RawMessage
	if d.Decode(&raw) != nil {
		return nil, model.ErrInvalid
	}
	if len(raw) > model.MaxRecord {
		return nil, model.ErrLimit
	}
	var v model.Values
	if model.Decode(raw, &v) != nil || v == nil {
		return nil, rowFailure{r.count + 1}
	}
	return v, nil
}

// Batch returns at most ten records initially, then fixed-size batches.
func (r *Reader) Batch() ([]model.Values, Preview, error) {
	p := Preview{Errors: []RowError{}, Sample: []model.Values{}, Valid: true}
	if r.done {
		return nil, p, io.EOF
	}
	start := r.count
	first := start == 0
	size := BatchSize
	if first {
		size = SampleRows
	}
	fields, mapping, old, headers, infer := r.fields, r.mapping, r.old, r.headers, r.infer
	format := "json"
	if r.csv != nil {
		format = "csv"
	}
	var offset int64
	if r.csv != nil {
		offset = r.csv.InputOffset()
	}
	var source []model.Values
	for len(source) < size {
		v, err := r.next()
		if err == io.EOF {
			r.done = true
			break
		}
		if err != nil {
			msg := "This JSON row must be an object."
			switch err.(type) {
			case *csv.ParseError:
				msg = "This CSV row is malformed."
			case rowFailure:
			default:
				return nil, p, err
			}
			p.Valid = false
			p.Rows = r.count + 1
			p.Errors = append(p.Errors, RowError{p.Rows, model.FieldErrors{"": msg}})
			return nil, p, nil
		}
		source = append(source, v)
		r.count++
		// Ignored CSV columns can be much larger than the mapped record.
		if !first && r.csv != nil && r.csv.InputOffset()-offset >= 4<<20 {
			break
		}
	}
	if len(source) == 0 {
		if first {
			return nil, p, model.ErrInvalid
		}
		return nil, p, io.EOF
	}
	keys := map[string]bool{}
	for _, row := range source {
		for key := range row {
			if !keys[key] {
				p.Keys = append(p.Keys, key)
				keys[key] = true
			}
		}
	}
	if len(keys) > 64 {
		return nil, p, model.ErrInvalid
	}
	sort.Strings(p.Keys)
	if infer && first {
		if format == "csv" {
			p.Keys = headers
		}
		fields = inferFields(p.Keys, source, old, format == "csv")
		if e := model.ValidateSchema(fields); e != nil {
			return nil, p, e
		}
		p.Fields = fields
		if len(old) == 0 {
			mapping = make(map[string]string, len(fields))
			for i, key := range p.Keys {
				mapping[key] = fields[i].ID
			}
		}
	}
	r.fields, r.mapping = fields, mapping
	for key, id := range mapping {
		if !model.Text(key, 100, true) {
			return nil, p, model.ErrInvalid
		}
		if id != "" {
			if _, ok := model.FieldByID(fields, id); !ok {
				return nil, p, model.ErrInvalid
			}
		}
	}
	target := func(key string) (model.Field, bool, bool) {
		if id, explicit := mapping[key]; explicit {
			if id == "" {
				return model.Field{}, false, true
			}
			f, ok := model.FieldByID(fields, id)
			return f, ok, false
		}
		if f, ok := model.FieldByID(fields, key); ok {
			return f, true, false
		}
		label := key
		if f, ok := model.FieldByID(old, key); ok {
			label = f.Label
		}
		for _, f := range fields {
			if f.Label == label {
				return f, true, false
			}
		}
		return model.Field{}, false, false
	}
	out := make([]model.Values, 0, len(source))
	for i, row := range source {
		values := model.Values{}
		errs := model.FieldErrors{}
		for key, val := range row {
			f, ok, skip := target(key)
			if skip {
				continue
			}
			if !ok {
				errs[key] = "This field is unavailable."
				continue
			}
			if _, exists := values[f.ID]; exists {
				errs[f.ID] = "Two input columns map to the same field."
				continue
			}
			if infer && len(old) == 0 && format == "json" && f.Type == "text" && val != nil {
				if _, ok := val.(string); !ok {
					raw, _ := json.Marshal(val)
					val = string(raw)
				}
			}
			if format == "csv" {
				text := val.(string)
				if text == Unset {
					continue
				}
				if text == Null {
					val = nil
				} else {
					text = strings.TrimPrefix(text, `\`)
					if !strings.HasPrefix(row[key].(string), `\\`) {
						text = row[key].(string)
					}
					switch f.Type {
					case "boolean", "json":
						var v any
						if model.Decode([]byte(text), &v) != nil {
							errs[f.ID] = "This value does not match the field type."
							continue
						}
						val = v
					default:
						val = text
					}
				}
			}
			if f.Type == "number" {
				if n, ok := val.(json.Number); ok {
					val = string(n)
				}
			}
			if f.Type == "enum" && val != nil {
				if s, ok := val.(string); ok {
					label := s
					if of, exists := model.FieldByID(old, key); exists {
						for _, ch := range of.Choices {
							if ch.ID == s {
								label = ch.Label
							}
						}
					}
					if !model.ValidateValue(f, s) {
						for _, ch := range f.Choices {
							if ch.Label == label {
								val = ch.ID
								break
							}
						}
					}
				}
			}
			values[f.ID] = val
		}
		if e := model.ValidateValues(fields, values); e != nil {
			if fe, ok := e.(model.FieldErrors); ok {
				for k, v := range fe {
					errs[k] = v
				}
			} else {
				errs[""] = "This record exceeds its capacity."
			}
		}
		if len(errs) > 0 {
			p.Valid = false
			if len(p.Errors) < 20 {
				p.Errors = append(p.Errors, RowError{start + i + 1, errs})
			}
		}
		out = append(out, values)
		if first {
			p.Sample = append(p.Sample, values)
		}
	}
	p.Rows = start + len(out)
	return out, p, nil
}
func CSVValue(f model.Field, v any, present bool) string {
	if !present {
		return Unset
	}
	if v == nil {
		return Null
	}
	s := model.Display(f, v)
	if f.Type == "text" || f.Type == "url" || f.Type == "enum" {
		trimmed := strings.TrimLeft(s, " \t\r\n")
		if strings.ContainsAny(s[:min(1, len(s))], "\t\r\n") || len(trimmed) > 0 && strings.ContainsRune("=+-@", rune(trimmed[0])) {
			s = "'" + s
		}
	}
	if strings.HasPrefix(s, `\`) {
		s = `\` + s
	}
	return s
}

func parse(raw []byte, format string, fields []model.Field, mapping map[string]string, infer bool) ([]model.Values, Preview, error) {
	r, e := Open(bytes.NewReader(raw), format, fields, mapping, infer)
	if e != nil {
		return nil, Preview{}, e
	}
	rows, p, e := r.Batch()
	p.FileDigest = FileDigest(raw)
	for e == nil && p.Valid {
		batch, next, err := r.Batch()
		if err == io.EOF {
			break
		}
		if err != nil || !next.Valid {
			return nil, next, err
		}
		rows = append(rows, batch...)
		p.Rows = next.Rows
	}
	return rows, p, e
}
