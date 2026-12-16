// Package transfer uses standard CSV/JSON codecs with explicit unset semantics.
package transfer

import (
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

const MaxUpload = 5 << 20
const MaxImportRows = 1000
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

func parse(raw []byte, format string, fields []model.Field, mapping map[string]string, infer bool) ([]model.Values, Preview, error) {
	p := Preview{FileDigest: FileDigest(raw), Errors: []RowError{}, Sample: []model.Values{}, Valid: true}
	if len(raw) > MaxUpload {
		return nil, p, model.ErrLimit
	}
	if !utf8.Valid(raw) {
		return nil, p, model.ErrInvalid
	}
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	var source []model.Values
	var headers []string
	var old []model.Field
	switch format {
	case "json":
		var e error
		source, old, e = readJSON(raw)
		if failure, ok := e.(rowFailure); ok {
			p.Valid = false
			p.Rows = failure.row
			p.Errors = append(p.Errors, RowError{failure.row, model.FieldErrors{"": "This JSON row must be an object."}})
			return nil, p, nil
		}
		if e != nil {
			return nil, p, e
		}

	case "csv":
		r := csv.NewReader(bytes.NewReader(raw))
		var e error
		headers, e = r.Read()
		if e != nil {
			return nil, p, model.ErrInvalid
		}
		if len(headers) > 64 {
			return nil, p, model.ErrInvalid
		}
		seen := map[string]bool{}
		for _, h := range headers {
			if h == "" || seen[h] {
				return nil, p, model.ErrInvalid
			}
			seen[h] = true
		}
		for {
			row, e := r.Read()
			if e == io.EOF {
				break
			}
			if e != nil {
				p.Valid = false
				p.Rows = len(source) + 1
				row := len(source) + 1
				if parse, ok := e.(*csv.ParseError); ok {
					row = max(1, parse.Line-1)
				}
				p.Errors = append(p.Errors, RowError{row, model.FieldErrors{"": "This CSV row is malformed."}})
				return nil, p, nil
			}
			v := model.Values{}
			for i, k := range headers {
				v[k] = row[i]
			}
			source = append(source, v)
			if len(source) > MaxImportRows {
				return nil, p, model.ErrLimit
			}
		}
	default:
		return nil, p, model.ErrInvalid
	}
	if len(source) == 0 {
		return nil, p, model.ErrInvalid
	}
	if len(source) > MaxImportRows {
		return nil, p, model.ErrLimit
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
	if infer {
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
				p.Errors = append(p.Errors, RowError{i + 1, errs})
			}
		}
		out = append(out, values)
		if len(p.Sample) < 5 {
			p.Sample = append(p.Sample, values)
		}
	}
	p.Rows = len(out)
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

// Read at most 1,000 row objects even if an upload contains millions of tiny values.
func readJSON(raw []byte) ([]model.Values, []model.Field, error) {
	if e := model.CheckJSON(raw); e != nil {
		return nil, nil, e
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var records []model.Values
	var fields []model.Field
	readRows := func() error {
		token, e := d.Token()
		if e != nil || token != json.Delim('[') {
			return model.ErrInvalid
		}
		for d.More() {
			if len(records) >= MaxImportRows {
				return model.ErrLimit
			}
			var row json.RawMessage
			if e = d.Decode(&row); e != nil {
				return model.ErrInvalid
			}
			if len(row) > model.MaxRecord {
				return model.ErrLimit
			}
			var v model.Values
			if e = model.Decode(row, &v); e != nil || v == nil {
				return rowFailure{len(records) + 1}
			}
			records = append(records, v)
		}
		_, e = d.Token()
		return e
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil, model.ErrInvalid
	}
	if trimmed[0] == '[' {
		if e := readRows(); e != nil {
			return nil, nil, e
		}
	} else {
		token, e := d.Token()
		if e != nil || token != json.Delim('{') {
			return nil, nil, model.ErrInvalid
		}
		for d.More() {
			token, e := d.Token()
			if e != nil {
				return nil, nil, model.ErrInvalid
			}
			switch token {
			case "schema":
				var schema json.RawMessage
				if e = d.Decode(&schema); e != nil {
					return nil, nil, model.ErrInvalid
				}
				if len(schema) > model.MaxSchema {
					return nil, nil, model.ErrLimit
				}
				if e = model.Decode(schema, &fields); e != nil {
					return nil, nil, e
				}
				if e = model.ValidateSchema(fields); e != nil {
					return nil, nil, e
				}
			case "records":
				if e = readRows(); e != nil {
					return nil, nil, e
				}
			default:
				return nil, nil, model.ErrInvalid
			}
		}
		if _, e = d.Token(); e != nil {
			return nil, nil, model.ErrInvalid
		}
	}
	return records, fields, nil
}
