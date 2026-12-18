// Package model defines bounded schemas and lossless values shared by storage and transfer.
package model

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

var ErrInvalid = errors.New("invalid input")
var ErrConflict = errors.New("stale revision")
var ErrLimit = errors.New("capacity reached")

// FieldErrors use stable field IDs, with English source messages for localization.
type FieldErrors map[string]string

func (e FieldErrors) Error() string { return "invalid fields" }

type Choice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}
type Field struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Type     string   `json:"type"`
	Required bool     `json:"required"`
	Choices  []Choice `json:"choices,omitempty"`
}
type Values map[string]any

const MaxRecord = 64 << 10
const MaxSchema = 64 << 10
const DefaultMaxJoins = 3
const MaxViewJoins = 12
const MaxRows = 10000
const MaxOwnerBytes = 100 << 20
const MaxCollections = 128
const MaxViews = 64
const MaxSchemas = 256

func ID(s string) bool { v, e := uuid.Parse(s); return e == nil && v != uuid.Nil && v.String() == s }
func Text(s string, n int, required bool) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= n && (!required || strings.TrimSpace(s) != "")
}
func Digest(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Decode rejects duplicates before a map or PostgreSQL JSONB can discard them.
// A token walk bounds nesting and rejects unsupported Unicode/NUL data as well.
func CheckJSON(raw []byte) error {
	if !utf8.Valid(raw) || bytes.Contains(raw, []byte{0}) {
		return ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var walk func(int) error
	walk = func(depth int) error {
		if depth > 32 {
			return ErrInvalid
		}
		t, e := d.Token()
		if e != nil {
			return ErrInvalid
		}
		switch v := t.(type) {
		case json.Delim:
			if v != '{' && v != '[' {
				return ErrInvalid
			}
			keys := map[string]bool{}
			for d.More() {
				if v == '{' {
					k, e := d.Token()
					if e != nil {
						return ErrInvalid
					}
					s, ok := k.(string)
					if !ok || keys[s] || strings.ContainsRune(s, 0) {
						return ErrInvalid
					}
					keys[s] = true
				}
				if e := walk(depth + 1); e != nil {
					return e
				}
			}
			end, e := d.Token()
			if e != nil || v == '{' && end != json.Delim('}') || v == '[' && end != json.Delim(']') {
				return ErrInvalid
			}
		case string:
			if strings.ContainsRune(v, 0) {
				return ErrInvalid
			}
		}
		return nil
	}
	if e := walk(0); e != nil {
		return e
	}
	if _, e := d.Token(); e != io.EOF {
		return ErrInvalid
	}
	return nil
}

func Decode(raw []byte, dst any) error {
	if e := CheckJSON(raw); e != nil {
		return e
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	d.DisallowUnknownFields()
	if e := d.Decode(dst); e != nil {
		return ErrInvalid
	}
	return nil
}

func ValidateSchema(fields []Field) error {
	if len(fields) < 1 || len(fields) > 64 {
		return ErrInvalid
	}
	raw, _ := json.Marshal(fields)
	if len(raw) > MaxSchema {
		return ErrLimit
	}
	ids, labels := map[string]bool{}, map[string]bool{}
	for _, f := range fields {
		label := strings.TrimSpace(f.Label)
		if !ID(f.ID) || ids[f.ID] || !Text(label, 100, true) || label != f.Label || labels[label] {
			return ErrInvalid
		}
		ids[f.ID] = true
		labels[label] = true
		switch f.Type {
		case "text", "url", "number", "boolean", "date", "json":
			if len(f.Choices) > 0 {
				return ErrInvalid
			}
		case "enum":
			if len(f.Choices) < 1 || len(f.Choices) > 128 {
				return ErrInvalid
			}
			ci, cl := map[string]bool{}, map[string]bool{}
			for _, c := range f.Choices {
				if !ID(c.ID) || ci[c.ID] || !Text(c.Label, 100, true) || strings.TrimSpace(c.Label) != c.Label || cl[c.Label] {
					return ErrInvalid
				}
				ci[c.ID] = true
				cl[c.Label] = true
			}
		default:
			return ErrInvalid
		}
	}
	return nil
}

var decimal = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]{1,6})?$`)

func Decimal(s string) bool {
	if !decimal.MatchString(s) {
		return false
	}
	digits := strings.ReplaceAll(strings.TrimPrefix(s, "-"), ".", "")
	return len(digits) <= 18
}
func ValidateValue(f Field, v any) bool {
	if v == nil {
		return !f.Required
	}
	s, isString := v.(string)
	switch f.Type {
	case "text":
		return isString && Text(s, 32000, false)
	case "url":
		if !isString || !Text(s, 4096, true) || strings.ContainsAny(s, " \r\n\t") {
			return false
		}
		u, e := url.Parse(s)
		return e == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
	case "number":
		return isString && Decimal(s)
	case "date":
		if !isString {
			return false
		}
		t, e := time.Parse("2006-01-02", s)
		return e == nil && t.Year() >= 1 && t.Year() <= 9999 && t.Format("2006-01-02") == s
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "enum":
		if !isString {
			return false
		}
		for _, c := range f.Choices {
			if c.ID == s {
				return true
			}
		}
		return false
	case "json":
		switch v.(type) {
		case map[string]any, []any:
			raw, e := json.Marshal(v)
			if e != nil {
				return false
			}
			var bounded any
			return len(raw) <= MaxRecord && Decode(raw, &bounded) == nil
		}
		return false
	}
	return false
}
func ValidateValues(fields []Field, values Values) error {
	if values == nil {
		return ErrInvalid
	}
	known := map[string]Field{}
	errs := FieldErrors{}
	for _, f := range fields {
		known[f.ID] = f
		v, ok := values[f.ID]
		if ok && v != nil && f.Type == "json" {
			raw, e := json.Marshal(v)
			if e != nil || len(raw) > MaxRecord {
				return ErrLimit
			}
			var precise any
			if e = Decode(raw, &precise); e != nil {
				return e
			}
			precise, e = canonicalJSON(precise)
			if e != nil {
				return FieldErrors{f.ID: "This value does not match the field type."}
			}
			values[f.ID] = precise
			v = precise
		}
		if f.Required && (!ok || v == nil) {
			errs[f.ID] = "A required value is missing."
		} else if ok && !ValidateValue(f, v) {
			errs[f.ID] = "This value does not match the field type."
		}
	}
	for id := range values {
		if _, ok := known[id]; !ok {
			errs[id] = "This field is unavailable."
		}
	}
	if len(errs) > 0 {
		return errs
	}
	raw, e := json.Marshal(values)
	if e != nil {
		return ErrInvalid
	}
	if len(raw) > MaxRecord {
		return ErrLimit
	}
	var check any
	return Decode(raw, &check)
}
func FieldByID(fields []Field, id string) (Field, bool) {
	for _, f := range fields {
		if f.ID == id {
			return f, true
		}
	}
	return Field{}, false
}
func Display(f Field, v any) string {
	if v == nil {
		return ""
	}
	if f.Type == "enum" {
		for _, c := range f.Choices {
			if c.ID == v {
				return c.Label
			}
		}
	}
	if s, ok := v.(string); ok {
		return s
	}
	b, e := json.Marshal(v)
	if e != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
