package ingest

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/model"
	"testing"
	"time"
)

func TestMappingExactValues(t *testing.T) {
	f := model.Field{ID: uuid.NewString(), Label: "Number", Type: "number", Required: true}
	m := Mapping{{Field: f.ID, Source: "value"}}
	for _, tc := range []struct{ raw, want string }{{"42.75", "42.75"}, {"4.275e1", "42.75"}, {"9007199254740993", "9007199254740993"}, {"-0", "0"}, {"1e-6", "0.000001"}, {"1e-7", ""}, {"9999999999999999999", ""}, {`"42.75"`, ""}, {"null", ""}} {
		v, e := m.Apply([]model.Field{f}, []byte(tc.raw), time.Now())
		if tc.want == "" {
			if e == nil {
				t.Fatal(tc.raw, v)
			}
		} else if e != nil || v[f.ID] != tc.want {
			t.Fatal(tc.raw, v, e)
		}
	}
	f.Required = false
	key := "a.b"
	m = Mapping{{Field: f.ID, Source: "key", Key: &key}}
	for _, tc := range []struct {
		raw     string
		present bool
	}{{`{}`, false}, {`{"a.b":null}`, true}} {
		v, e := m.Apply([]model.Field{f}, []byte(tc.raw), time.Now())
		if e != nil {
			t.Fatal(e)
		}
		_, ok := v[f.ID]
		if ok != tc.present {
			t.Fatal(v)
		}
	}
	if _, e := m.Apply([]model.Field{f}, []byte(`[]`), time.Now()); e == nil {
		t.Fatal("array extraction")
	}
	for _, invalid := range []Mapping{{{Field: f.ID, Source: "date"}}, {{Field: f.ID, Source: "constant", Value: json.RawMessage(`"1"`)}}, {{Field: f.ID, Source: "value"}, {Field: f.ID, Source: "key", Key: &key}}} {
		if invalid.Validate([]model.Field{f}) == nil {
			t.Fatal(invalid)
		}
	}
}

func TestTypedNumberConstant(t *testing.T) {
	number := model.Field{ID: uuid.NewString(), Label: "Constant", Type: "number", Required: true}
	data := model.Field{ID: uuid.NewString(), Label: "Data", Type: "text", Required: true}
	m := Mapping{{Field: number.ID, Source: "constant", Value: json.RawMessage(`4.275e1`)}, {Field: data.ID, Source: "value"}}
	values, e := m.Apply([]model.Field{number, data}, []byte(`"HUF"`), time.Now())
	if e != nil || values[number.ID] != "42.75" {
		t.Fatal(values, e)
	}
	m[0].Value = json.RawMessage(`0.0000001`)
	if m.Validate([]model.Field{number, data}) == nil {
		t.Fatal("constant precision loss")
	}
}

func TestMappingNestedJSONAndURL(t *testing.T) {
	details, link := "details", "link"
	fields := []model.Field{
		{ID: uuid.NewString(), Label: "Details", Type: "json", Required: true},
		{ID: uuid.NewString(), Label: "Link", Type: "url", Required: true},
	}
	m := Mapping{{Field: fields[0].ID, Source: "key", Key: &details}, {Field: fields[1].ID, Source: "key", Key: &link}}
	const nested = `{"sensors":[{"reading":9007199254740993}]}`
	raw := []byte(`{"details":` + nested + `,"link":"https://example.org/device"}`)
	values, err := m.Apply(fields, raw, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(values[fields[0].ID])
	if err != nil || string(got) != nested || values[fields[1].ID] != "https://example.org/device" {
		t.Fatal(values, err)
	}
}
