package transfer

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/model"
	"io"
	"strings"
	"testing"
)

func TestCSVAndJSONTransfer(t *testing.T) {
	text, num, js, en := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	choice := uuid.NewString()
	fields := []model.Field{{ID: text, Label: "Device", Type: "text"}, {ID: num, Label: "Capacity", Type: "number"}, {ID: js, Label: "Data", Type: "json"}, {ID: en, Label: "Health", Type: "enum", Choices: []model.Choice{{ID: choice, Label: "Good"}}}}
	raw := []byte("Device,Capacity,Data,Health\n\"\",79.123456,\"{\"\"n\"\":9007199254740993}\",Good\n\\N,80,\\N,\\N\n\\\\N,\\0,\\N,\\N\n")
	rows, p, e := Parse(raw, "csv", fields, nil)
	if e != nil || !p.Valid || len(rows) != 3 || rows[0][text] != "" || rows[0][num] != "79.123456" || rows[0][en] != choice {
		t.Fatal(rows, p, e)
	}
	if _, ok := rows[1][text]; ok {
		t.Fatal("unset became text")
	}
	if rows[2][text] != `\N` || rows[2][num] != nil {
		t.Fatal(rows[2])
	}
	data, _ := json.Marshal(Envelope{Schema: fields, Records: rows})
	again, p, e := Parse(data, "json", fields, nil)
	if e != nil || !p.Valid || model.Digest(rows) != model.Digest(again) {
		t.Fatal("lossy JSON", string(data), again, p, e)
	}
	for _, v := range []string{"=SUM(A1)", "  +cmd", "-cmd", "@cmd", "\tformula"} {
		if CSVValue(fields[0], v, true)[0] != '\'' {
			t.Fatal("formula unprotected", v)
		}
	}
	for _, bad := range []string{"Device,Device\nx,y\n", "Device,Capacity\nx,1.1234567\n", "Device,Capacity\nx,NaN\n"} {
		_, p, e := Parse([]byte(bad), "csv", fields, nil)
		if e == nil && p.Valid {
			t.Fatal("invalid CSV accepted")
		}
	}
	_, p, e = Parse([]byte(`[{"unknown":"x"}]`), "json", fields, nil)
	if e != nil || p.Valid || len(p.Errors) != 1 {
		t.Fatal(p, e)
	}
	_, p, e = Parse([]byte(`[{"unknown":"x"}]`), "json", fields, map[string]string{"unknown": text})
	if e != nil || !p.Valid {
		t.Fatal(p, e)
	}
}

func TestBoundedJSONRowsAndEnvelopeMapping(t *testing.T) {
	f := model.Field{ID: uuid.NewString(), Label: "Device", Type: "text"}
	old := f
	old.ID = uuid.NewString()
	env, _ := json.Marshal(Envelope{Schema: []model.Field{old}, Records: []model.Values{{old.ID: "Phone"}}})
	rows, p, e := Parse(env, "json", []model.Field{f}, nil)
	if e != nil || !p.Valid || rows[0][f.ID] != "Phone" {
		t.Fatal(rows, p, e)
	}
	rows1001 := []model.Values{}
	for range 1001 {
		rows1001 = append(rows1001, model.Values{})
	}
	raw, _ := json.Marshal(rows1001)
	if rows, p, e := Parse(raw, "json", []model.Field{f}, nil); e != nil || len(rows) != 1001 || len(p.Sample) != 10 {
		t.Fatal("row bound")
	}
}

func TestMalformedRowsIdentifyLocation(t *testing.T) {
	f := model.Field{ID: uuid.NewString(), Label: "Device", Type: "text"}
	for _, tc := range []struct{ raw, format string }{{"Device\n\"unterminated", "csv"}, {`[{"Device":"ok"},12]`, "json"}} {
		_, p, e := Parse([]byte(tc.raw), tc.format, []model.Field{f}, nil)
		if e != nil || p.Valid || len(p.Errors) != 1 || p.Errors[0].Row < 1 {
			t.Fatal(p, e)
		}
	}
}

func TestInferCSV(t *testing.T) {
	raw := []byte("Zip,Count,Active,Date,Link,Other\n001,2.50,true,2026-02-01,https://example.org,3\n123,\\N,false,\\0,\\N,unknown\n")
	rows, p, e := Infer(raw, "csv")
	if e != nil || !p.Valid || len(rows) != 2 || len(p.Fields) != 6 {
		t.Fatal(p, e)
	}
	for i, kind := range []string{"text", "number", "boolean", "date", "url", "text"} {
		if p.Fields[i].Type != kind {
			t.Fatal(p.Fields)
		}
	}
	if rows[0][p.Fields[0].ID] != "001" || rows[0][p.Fields[1].ID] != "2.50" || rows[1][p.Fields[2].ID] != false {
		t.Fatal(rows)
	}
	if _, ok := rows[1][p.Fields[1].ID]; ok {
		t.Fatal("unset lost")
	}
	if v, ok := rows[1][p.Fields[3].ID]; !ok || v != nil {
		t.Fatal("null lost")
	}
}

func TestInferJSON(t *testing.T) {
	rows, p, e := Infer([]byte(`[{"a":1,"b":{"id":123456789012345678901},"c":null},{"a":"abc","d":12.30}]`), "json")
	if e != nil || !p.Valid || len(p.Fields) != 4 {
		t.Fatal(p, e)
	}
	f := p.Fields
	if rows[0][f[0].ID] != "1" || f[1].Type != "json" || model.Display(f[1], rows[0][f[1].ID]) != `{"id":123456789012345678901}` || f[2].Type != "text" || rows[1][f[3].ID] != "12.30" {
		t.Fatal(rows, f)
	}
	id, choice := uuid.NewString(), uuid.NewString()
	raw, _ := json.Marshal(Envelope{Schema: []model.Field{{ID: id, Label: "Color", Type: "enum", Required: true, Choices: []model.Choice{{ID: choice, Label: "Red"}}}}, Records: []model.Values{{id: choice}}})
	rows, p, e = Infer(raw, "json")
	if e != nil || !p.Valid || len(p.Fields) != 1 {
		t.Fatal(p, e)
	}
	field := p.Fields[0]
	if field.ID == id || !field.Required || field.Choices[0].ID == choice || rows[0][field.ID] != field.Choices[0].ID {
		t.Fatal(field, rows)
	}
	for _, bad := range []string{`[]`, `[{}]`, `[{"a":1,"a":2}]`, `[{"a":1},null]`, `[{" a":1,"a":2}]`} {
		if _, p, e := Infer([]byte(bad), "json"); e == nil && p.Valid {
			t.Fatal(bad)
		}
	}
}

func TestLargeCSVStream(t *testing.T) {
	input := strings.NewReader("Text\n" + strings.Repeat(strings.Repeat("x", 6000)+"\n", 1100))
	reader, err := Open(input, "csv", nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	rows, p, err := reader.Batch()
	if err != nil || !p.Valid || len(rows) != 10 || input.Len() < 5<<20 {
		t.Fatal("preview consumed too much input", err)
	}
	count := len(rows)
	for {
		batch, p, err := reader.Batch()
		if err == io.EOF {
			break
		}
		if err != nil || !p.Valid || len(batch) > BatchSize {
			t.Fatal("invalid batch", err)
		}
		count += len(batch)
	}
	if count != 1100 {
		t.Fatal(count)
	}
}

func TestJSONPreviewStopsBeforeInvalidTail(t *testing.T) {
	sample := "[" + strings.Repeat(`{"n":1},`, 9) + `{"n":1}`
	for _, tail := range []string{"", "] trailing", `,{"n":2,"n":3}]`, `,{"n":"bad"}]`} {
		reader, err := Open(strings.NewReader(sample+tail), "json", nil, nil, true)
		if err != nil {
			t.Fatal(err)
		}
		_, p, err := reader.Batch()
		if err != nil || !p.Valid || len(p.Sample) != 10 {
			t.Fatal(p, err)
		}
		if _, p, err = reader.Batch(); err == io.EOF || err == nil && p.Valid {
			t.Fatal("accepted invalid tail", tail)
		}
	}
}
