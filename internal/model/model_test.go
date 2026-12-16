package model

import (
	"encoding/json"
	"github.com/google/uuid"
	"strings"
	"testing"
)

func TestStrictJSONAndTypes(t *testing.T) {
	for _, raw := range []string{`{"x":1,"x":2}`, `{"x":{"a":1,"a":2}}`, `[] {}`, `{"x":"\u0000"}`, strings.Repeat("[", 34) + strings.Repeat("]", 34), string([]byte{0xff})} {
		var v any
		if Decode([]byte(raw), &v) == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	id := uuid.NewString()
	f := Field{ID: id, Label: "Capacity", Type: "number", Required: true}
	for _, v := range []any{nil, 80.1, json.Number("80"), "1e3", "0001", "9999999999999999999", "1.0000001", "NaN"} {
		if ValidateValues([]Field{f}, Values{id: v}) == nil {
			t.Fatalf("accepted %v", v)
		}
	}
	for _, v := range []string{"80", "0.000001", "999999999999.999999", "-12.345"} {
		if e := ValidateValues([]Field{f}, Values{id: v}); e != nil {
			t.Fatal(v, e)
		}
	}
	for _, tc := range []struct {
		kind  string
		value any
		valid bool
	}{{"date", "2024-02-29", true}, {"date", "2025-02-29", false}, {"date", "0000-01-01", false}, {"url", "https://example.com/a", true}, {"url", "javascript:alert(1)", false}, {"url", "https://u:p@example.com", false}, {"boolean", "true", false}, {"boolean", false, true}, {"json", []any{nil, json.Number("9007199254740993")}, true}, {"json", "{}", false}} {
		f.Type = tc.kind
		if got := ValidateValue(f, tc.value); got != tc.valid {
			t.Fatal(tc, got)
		}
	}
	f.Type = "text"
	if ValidateValues([]Field{f}, Values{id: "", uuid.NewString(): "x"}) == nil {
		t.Fatal("unknown key")
	}
	if ValidateValues([]Field{f}, Values{id: strings.Repeat("x", 65000)}) == nil {
		t.Fatal("oversized text")
	}
}
func TestSchemaIDsAndLabels(t *testing.T) {
	f := Field{ID: uuid.NewString(), Label: "A", Type: "text"}
	g := Field{ID: uuid.NewString(), Label: "B", Type: "enum", Choices: []Choice{{ID: uuid.NewString(), Label: "Good"}}}
	if e := ValidateSchema([]Field{f, g}); e != nil {
		t.Fatal(e)
	}
	g.Label = "A"
	if ValidateSchema([]Field{f, g}) == nil {
		t.Fatal("duplicate label")
	}
	g.Label = "B"
	g.ID = f.ID
	if ValidateSchema([]Field{f, g}) == nil {
		t.Fatal("duplicate id")
	}
}

func TestStructuredJSONNumberExpansionIsBounded(t *testing.T) {
	id := uuid.NewString()
	fields := []Field{{ID: id, Label: "JSON", Type: "json"}}
	for _, tc := range []struct{ number, want string }{{"1e3", "1000"}, {"12.3400e-2", "0.1234"}, {"-0e0", "0"}, {"9007199254740993", "9007199254740993"}, {"1e-3", "0.001"}} {
		values := Values{id: map[string]any{"n": json.Number(tc.number)}}
		if e := ValidateValues(fields, values); e != nil {
			t.Fatal(e)
		}
		raw, _ := json.Marshal(values[id])
		if string(raw) != `{"n":`+tc.want+`}` {
			t.Fatal(string(raw))
		}
	}
	for _, values := range []Values{{id: map[string]any{"n": json.Number("1e1000000")}}, {id: map[string]any{"n": json.Number("1e-1000000")}}} {
		if ValidateValues(fields, values) == nil {
			t.Fatal("unbounded JSONB exponent")
		}
	}
	huge := []any{}
	for range 100 {
		huge = append(huge, json.Number("1e1000"))
	}
	if ValidateValues(fields, Values{id: huge}) == nil {
		t.Fatal("expanded JSON quota bypass")
	}
}
