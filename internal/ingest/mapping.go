package ingest

import (
	"encoding/json"
	"github.com/razzie-cloud/collections/internal/model"
	"time"
)

type Assignment struct {
	Field  string          `json:"field"`
	Source string          `json:"source"`
	Key    *string         `json:"key,omitempty"`
	Value  json.RawMessage `json:"value,omitempty"`
}
type Mapping []Assignment

func (m Mapping) Validate(fields []model.Field) error {
	if len(m) == 0 || len(m) > 64 {
		return model.ErrInvalid
	}
	seen := map[string]bool{}
	data := false
	for _, a := range m {
		f, ok := model.FieldByID(fields, a.Field)
		if !ok || seen[a.Field] {
			return model.ErrInvalid
		}
		seen[a.Field] = true
		if a.Source != "key" && a.Key != nil || a.Source != "constant" && a.Value != nil {
			return model.ErrInvalid
		}
		switch a.Source {
		case "value":
			data = true
		case "key":
			if a.Key == nil || !model.Text(*a.Key, 256, false) {
				return model.ErrInvalid
			}
			data = true
		case "observed_at":
			if f.Type != "text" {
				return model.ErrInvalid
			}
		case "date":
			if f.Type != "date" {
				return model.ErrInvalid
			}
		case "constant":
			var v any
			if a.Value == nil || model.Decode(a.Value, &v) != nil {
				return model.ErrInvalid
			}
			if f.Type == "number" && v != nil {
				n, ok := v.(json.Number)
				if !ok {
					return model.ErrInvalid
				}
				var e error
				v, e = model.ExactDecimal(n)
				if e != nil {
					return model.ErrInvalid
				}
			}
			if !model.ValidateValue(f, v) {
				return model.ErrInvalid
			}
		default:
			return model.ErrInvalid
		}
	}
	if !data {
		return model.ErrInvalid
	}
	for _, f := range fields {
		if f.Required && !seen[f.ID] {
			return model.ErrInvalid
		}
	}
	return nil
}
func (m Mapping) Apply(fields []model.Field, raw []byte, observed time.Time) (model.Values, error) {
	if e := m.Validate(fields); e != nil {
		return nil, e
	}
	var data any
	if e := model.Decode(raw, &data); e != nil {
		return nil, e
	}
	out := model.Values{}
	for _, a := range m {
		f, _ := model.FieldByID(fields, a.Field)
		var v any
		switch a.Source {
		case "value":
			v = data
		case "key":
			object, ok := data.(map[string]any)
			if !ok {
				return nil, model.FieldErrors{f.ID: "This value does not match the field type."}
			}
			var present bool
			v, present = object[*a.Key]
			if !present {
				continue
			}
		case "observed_at":
			v = observed.UTC().Format(Timestamp)
		case "date":
			v = observed.UTC().Format("2006-01-02")
		case "constant":
			if e := model.Decode(a.Value, &v); e != nil {
				return nil, e
			}
		}
		if f.Type == "number" && v != nil {
			number, ok := v.(json.Number)
			if !ok {
				return nil, model.FieldErrors{f.ID: "This value does not match the field type."}
			}
			var e error
			v, e = model.ExactDecimal(number)
			if e != nil {
				return nil, model.FieldErrors{f.ID: "This value does not match the field type."}
			}
		}
		out[f.ID] = v
	}
	return out, model.ValidateValues(fields, out)
}
