package transfer

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/model"
)

// Infer validates every row against the schema proposed for a new collection.
func Infer(raw []byte, format string) ([]model.Values, Preview, error) {
	return parse(raw, format, nil, nil, true)
}

func inferFields(keys []string, rows []model.Values, old []model.Field, csv bool) []model.Field {
	// Preserve exported labels, order and constraints, with fresh local IDs.
	if len(old) > 0 {
		fields := append([]model.Field(nil), old...)
		for i, f := range fields {
			fields[i].ID = uuid.NewString()
			fields[i].Choices = append([]model.Choice(nil), f.Choices...)
			for j := range f.Choices {
				fields[i].Choices[j].ID = uuid.NewString()
			}
		}
		return fields
	}
	fields := make([]model.Field, 0, len(keys))
	for _, key := range keys {
		kind := ""
		for _, row := range rows {
			v := row[key]
			if v == nil || csv && (v == Unset || v == Null) {
				continue
			}
			next := valueType(v, csv)
			if kind == "" {
				kind = next
			} else if kind != next {
				kind = "text"
				break
			}
		}
		if kind == "" {
			kind = "text"
		}
		fields = append(fields, model.Field{ID: uuid.NewString(), Label: strings.TrimSpace(key), Type: kind})
		// Mixed scalar columns and decimals outside the numeric bounds keep their spelling.
		if !csv && kind == "text" {
			for _, row := range rows {
				switch v := row[key].(type) {
				case json.Number, bool, map[string]any, []any:
					b, _ := json.Marshal(v)
					row[key] = string(b)
				}
			}
		}
	}
	return fields
}

func valueType(v any, csv bool) string {
	switch x := v.(type) {
	case bool:
		return "boolean"
	case json.Number:
		if model.Decimal(string(x)) {
			return "number"
		}
	case map[string]any, []any:
		return "json"
	case string:
		if csv {
			if x == "true" || x == "false" {
				return "boolean"
			}
			if model.Decimal(x) {
				return "number"
			}
		}
		for _, kind := range []string{"date", "url"} {
			if model.ValidateValue(model.Field{Type: kind}, x) {
				return kind
			}
		}
	}
	return "text"
}
