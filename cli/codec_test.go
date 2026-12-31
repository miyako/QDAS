package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const head2 = "K0100 2\r\nK1001 P\r\nK1002 Part\r\nK2001/1 1\r\nK2002/1 A\r\nK2001/2 2\r\nK2002/2 B\r\n"

// v lets test vectors use the symbols printed in the Q-DAS manual.
func v(s string) string {
	return strings.NewReplacer("¤", sepCharacteristic, "¶", sepAdditional).Replace(s)
}

func parse(t *testing.T, text string) *Document {
	t.Helper()
	r := newReader()
	if err := r.read("input", v(text)); err != nil {
		t.Fatalf("read: %+v", err)
	}
	doc, err := r.finish()
	if err != nil {
		t.Fatalf("finish: %+v", err)
	}
	return doc
}

func check(t *testing.T, doc *Document, characteristic int, want string) {
	t.Helper()
	for _, m := range doc.Characteristics[characteristic-1].Measurements {
		delete(m, "dateTime") // dates have their own tests
	}
	got, _ := json.Marshal(doc.Characteristics[characteristic-1].Measurements)
	if string(got) != want {
		t.Errorf("characteristic %d\n got %s\nwant %s", characteristic, got, want)
	}
}

func TestCarryOverInValueLines(t *testing.T) {
	doc := parse(t, head2+
		"1.50¶0¶12.03.98/14:12:35¶1,3¶#B1¶2¶7¶5¶[1 1,3 8]¶9¤1.8\r\n"+
		"1.51¤1.81\r\n"+
		"1.54¶0¶12.03.98/14:21:59¶0¶#¶0¤\r\n")
	check(t, doc, 1, `[{"K0001":1.50,"K0002":0,"K0004":"12.03.98/14:12:35","K0005":"1,3","K0006":"B1","K0007":2,"K0008":7,"K0010":5,"K0011":"[1 1,3 8]","K0012":9},`+
		`{"K0001":1.51,"K0002":0,"K0004":"12.03.98/14:12:35","K0006":"B1","K0007":2,"K0008":7,"K0010":5,"K0012":9},`+
		`{"K0001":1.54,"K0002":0,"K0004":"12.03.98/14:21:59","K0008":7,"K0010":5,"K0012":9}]`)
	check(t, doc, 2, `[{"K0001":1.8,"K0002":0},{"K0001":1.81,"K0002":0},{"K0001":null}]`)
}

func TestKFieldsDoNotCarryOver(t *testing.T) {
	doc := parse(t, head2+
		"K0001/1 10.1\r\nK0001/2 20.1\r\nK0002/0 0\r\nK0004/0 01.01.2017/22:45:23\r\nK0005/2 1\r\n"+
		"K0001/1 10,2\r\nK0006/1 B2\r\nK0001/2 20.2\r\nK0007/0/1 4\r\n")
	check(t, doc, 1, `[{"K0001":10.1,"K0002":0,"K0004":"01.01.2017/22:45:23","K0007":4},{"K0001":10.2,"K0002":0,"K0006":"B2"}]`)
	check(t, doc, 2, `[{"K0001":20.1,"K0002":0,"K0004":"01.01.2017/22:45:23","K0005":"1","K0007":4},{"K0001":20.2,"K0002":0}]`)
}

func TestZeroIndexIgnoresCharacteristicsOutsideTheRound(t *testing.T) {
	doc := parse(t, head2+"K0001/1 1\r\nK0001/2 2\r\nK0001/1 3\r\nK0002/0 255\r\n")
	check(t, doc, 1, `[{"K0001":1,"K0002":0},{"K0001":3,"K0002":255}]`)
	check(t, doc, 2, `[{"K0001":2,"K0002":0}]`)
}

func TestCountedCharacteristicsAndLists(t *testing.T) {
	doc := parse(t, "K0100 3\r\nK1001 P\r\nK1002 Part\r\nK2001 1¤2¤3\r\nK2002 A¤B¤C\r\nK2004/0 0\r\nK2004/2 1\r\nK5112/2 1\r\n"+
		"19.8¤25000¶2¶0¤50.2\r\nK0001/1 19.9\r\nK0020/2 1000\r\nK0021/2 1\r\nK0001/3 50.3\r\nK0002/0 0\r\n")
	check(t, doc, 1, `[{"K0001":19.8,"K0002":0},{"K0001":19.9,"K0002":0}]`)
	check(t, doc, 2, `[{"K0002":0,"K0020":25000,"K0021":2},{"K0002":0,"K0020":1000,"K0021":1}]`)
	if got := doc.Characteristics[2].Fields; got["K2001"] != "3" || got["K2004"] != "0" {
		t.Errorf("fields %v", got)
	}
	if !reflect.DeepEqual(doc.Records, []Record{{"K5112/2", "1"}}) {
		t.Errorf("records %v", doc.Records)
	}
}

func TestPartsOwnTheCharacteristicsBelowThem(t *testing.T) {
	doc := parse(t, "K0100 2\nK1001/1 P1\nK1002/1 One\nK2001/1 1\nK2002/1 A\nK1001/2 P2\nK1002/2 Two\nK2001/2 2\nK2002/2 B\nK1003/0 all\n1¤2\n")
	if len(doc.Parts) != 2 || doc.Parts[0].Fields["K1003"] != "all" || doc.Parts[1].Fields["K1001"] != "P2" ||
		doc.Characteristics[0].Part != 1 || doc.Characteristics[1].Part != 2 {
		t.Errorf("parts not assigned: %+v", doc)
	}
}

func TestRoundTrip(t *testing.T) {
	source := parse(t, head2+"K2004/2 1\r\nK0101 x\r\nK4000/1 cat\r\n"+
		"1.50¶0¶12.03.98/14:12:35¶1,3¶#B1¶2¶7¶5¶[1 1]¶9¤25000¶2¶0¶12.03.98/14:12:35\r\n"+
		"1.51¶256¶12.03.98/14:13:00¶¶#¶0¤25000¶0\r\n")
	want, _ := json.Marshal(source)
	for _, layout := range []string{"fields", "lines"} {
		description, values, err := encode(source, layout, dateRule{"auto", "dmy"})
		if err != nil {
			t.Fatalf("%s: %+v", layout, err)
		}
		again, _ := json.Marshal(parse(t, description+values))
		if string(again) != string(want) {
			t.Errorf("%s changed the document\n got %s\nwant %s", layout, again, want)
		}
	}
}

func writeOne(t *testing.T, layout, measurements string) (string, *Failure) {
	t.Helper()
	doc, err := parseDocument([]byte(`{"parts":[{"fields":{"K1001":"P","K1002":"Part"}}],"characteristics":[{"fields":{"K2001":1,"K2002":"A"},"measurements":` + measurements + `}]}`))
	if err != nil {
		return "", err
	}
	_, values, err := encode(doc, layout, dateRule{"auto", "dmy"})
	return values, err
}

func TestWriterCancelsCarryOver(t *testing.T) {
	got, err := writeOne(t, "lines", `[{"K0001":1.5,"K0006":"B1","K0008":7},{"K0001":1.6},{"K0001":null}]`)
	if want := v("1.5¶0¶¶0¶#B1¶0¶7\r\n1.6¶0¶¶0¶#¶0¶0\r\n0¶255\r\n"); err != nil || got != want {
		t.Errorf("got %q want %q (%v)", got, want, err)
	}
}

func TestWriterRejects(t *testing.T) {
	for _, c := range []struct{ layout, measurements, code string }{
		{"fields", `[{"K0001":1,"K0009":"a\r\nK0001/1 9"}]`, "invalid_document"},
		{"fields", `[{"K0001":1,"K0006":"a\u0014b"}]`, "invalid_document"},
		{"fields", `[{"K0001":"1.5"}]`, "invalid_document"},
		{"fields", `[{"K0001":1,"K0002":1.5}]`, "invalid_document"},
		{"fields", `[{"K0001":1,"K0006":"123456789012345678901"}]`, "invalid_document"},
		{"fields", `[{"K0020":1000,"K0021":1}]`, "invalid_document"},
		{"fields", `[{"K0001":1,"K0006":"B#1"}]`, "invalid_document"},
		{"fields", `[{"K0001":1,"typo":1}]`, "invalid_document"},
		{"lines", `[{"K0001":1,"K0009":"note"}]`, "unsupported"},
		{"lines", `[{"K0001":1,"K0004":"01.01.26"},{"K0001":2}]`, "unsupported"},
	} {
		if _, err := writeOne(t, c.layout, c.measurements); err == nil || err.Code != c.code || err.Path == "" {
			t.Errorf("%s %s: got %+v", c.layout, c.measurements, err)
		}
	}
}

func TestReaderRejectsWithLocation(t *testing.T) {
	for _, c := range []struct {
		text, code string
		line       int
	}{
		{"K1001 P\n", "malformed", 1}, {"K0100 0\n", "malformed", 1},
		{"K0100 999999999\n", "resource_limit", 1},
		{"K0100 1\nK2001/2 x\n", "malformed", 2}, {"K0100 1\n1¤2\n", "malformed", 2},
		{"K0100 1\nabc\n", "malformed", 2}, {"K0100 1\nK0001/0 1\n", "malformed", 2},
		{"K0100 1\nK0004/1 x\n", "malformed", 2}, {"K0100 1\nK0021/1 1\n", "malformed", 2},
		{"K0100 1\nK1001/900000000 x\n", "malformed", 2},
		{"K0100 1\nK0001/1/0/1/1/1 5\n", "unsupported", 2}, {"K0100 1\n1\nK0100 1\n", "unsupported", 3},
	} {
		if err := newReader().read("input", v(c.text)); err == nil || err.Code != c.code || err.Line != c.line {
			t.Errorf("%q: got %+v", c.text, err)
		}
	}
}

func TestNumbersKeepWrittenDigits(t *testing.T) {
	for in, want := range map[string]string{"19.80": "19.80", "10,123": "10.123", "+.5": "0.5", "007": "7", "-0.0": "-0.0", "5.": "5", "1.2E+3": "1.2e+3", " 4 ": "4"} {
		if got, ok := normalizeNumber(in); !ok || string(got) != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "-", ".", "1,2,3", "1.2.3", "0x10", "NaN", "1e999", "--1", "1e"} {
		if got, ok := normalizeNumber(in); ok {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}

func TestEncodings(t *testing.T) {
	for _, name := range []string{"utf-8", "utf-16le", "utf-16be", "windows-1252"} {
		data, used, err := encodeText("Ø 5 µm – €\r\n", name)
		if err != nil || used != name {
			t.Fatal(name, used, err)
		}
		text, detected, _, err := decodeText(data, "auto")
		if err != nil || text != "Ø 5 µm – €\r\n" || detected != name {
			t.Errorf("%s: %q %s %v", name, text, detected, err)
		}
	}
	if _, used, notes, _ := decodeText([]byte("日本"), "auto"); used != "windows-1252" || len(notes) != 1 {
		t.Error("UTF-8 without BOM must be reported")
	}
	if text, _, _, _ := decodeText([]byte("日本"), "utf-8"); text != "日本" {
		t.Error("explicit encoding ignored")
	}
	if _, _, err := encodeText("a\n日", "windows-1252"); err == nil || err.Line != 2 {
		t.Errorf("unmappable text accepted: %v", err)
	}
	if data, used, _ := encodeText("abc", "auto"); used != "ascii" || string(data) != "abc" {
		t.Error("ASCII must not gain a BOM")
	}
}

func TestDateOrders(t *testing.T) {
	for _, c := range []struct{ text, order, fallback, want string }{
		{"17.06.96", "auto", "", "1996-06-17T00:00:00"}, {"6/15/96/15:20:25", "auto", "", "1996-06-15T15:20:25"},
		{"96-4-26/5", "auto", "", "1996-04-26T05:00:00"}, {"1996-10-23/5:4:8pm", "auto", "", "1996-10-23T17:04:08"},
		{"03/04/2026/12:30a", "auto", "", "2026-03-04T00:30:00"}, {"03/04/2026", "dmy", "", "2026-04-03T00:00:00"},
		{"03.04.2026", "mdy", "", "2026-03-04T00:00:00"}, {"26/04/03", "ymd", "", "2026-04-03T00:00:00"},
		{"2026/04/03", "dmy", "", "2026-04-03T00:00:00"}, {"01.01.69", "auto", "", "1969-01-01T00:00:00"}, {"01.01.68", "auto", "", "2068-01-01T00:00:00"},
		{"03-04-2026", "auto", "dmy", "2026-04-03T00:00:00"}, {"03-04-2026", "auto", "mdy", "2026-03-04T00:00:00"},
		{"03-04-2026", "auto", "ymd", ""}, {"03-04-2026", "auto", "", ""},
		{"25/12/2026", "auto", "dmy", ""}, // never switches order silently
		{"30.02.2026", "auto", "", ""}, {"12.03/2026", "auto", "", ""}, {"1.1.26/25:00", "auto", "", ""},
		{"1.1.26/13:00pm", "auto", "", ""}, {"12 Mar 2026", "auto", "", ""},
	} {
		got, _, _, ok := dateRule{c.order, c.fallback}.parse(c.text)
		if ok != (c.want != "") || ok && got.Format(isoLayout) != c.want {
			t.Errorf("%s %s/%s: got %v %v want %q", c.text, c.order, c.fallback, got, ok, c.want)
		}
	}
}

func TestWriteDates(t *testing.T) {
	for _, c := range []struct{ order, fallback, k0004, iso, want string }{
		{"auto", "ymd", "12.03.98/5:4:8pm", "", "12.03.98/5:4:8pm"}, // verbatim
		{"auto", "ymd", "03/04/26", "2026-04-03T00:00:00", "03/04/26"},
		{"auto", "mdy", "", "2026-03-12T14:12:35", "03/12/2026/14:12:35"},
		{"auto", "dmy", "", "2026-03-12", "12.03.2026/00:00:00"},
		{"ymd", "dmy", "12.03.98/5:4:8pm", "", "1998-03-12/5:4:8pm"},
		{"mdy", "dmy", "12.03.98", "1998-03-12T00:00:00", "03/12/1998"},
		{"dmy", "mdy", "03/04/26", "2026-04-03T00:00:00", "03.04.2026"}, // dateTime wins over the separator rule
	} {
		m := Measurement{}
		if c.k0004 != "" {
			m["K0004"] = c.k0004
		}
		if c.iso != "" {
			m["dateTime"] = c.iso
		}
		if got, err := (dateRule{c.order, c.fallback}).writeDate("m", m); err != nil || got != c.want {
			t.Errorf("%+v: got %q %v", c, got, err)
		}
	}
	for _, m := range []Measurement{
		{"K0004": "12.03.98", "dateTime": "1998-03-13T00:00:00"}, {"dateTime": "2026-03-12T23:00:00Z"},
		{"dateTime": "2026-02-30"}, {"K0004": "soon"}, {"K0004": json.Number("1")},
	} {
		if got, err := (dateRule{"dmy", "dmy"}).writeDate("m", m); err == nil {
			t.Errorf("%v accepted as %q", m, got)
		}
	}
}

func TestEmptyPosition(t *testing.T) {
	text := "K0100 1\nK1001 P\nK1002 x\nK2001 1\nK2002 A\n" +
		"1¶0¶12.03.26¶0¶#B1¶2¶7\n2¶0¶¶0¶¶3\n3\n"
	for clear, want := range map[bool]string{
		false: `[{"K0001":1,"K0002":0,"K0004":"12.03.26","K0006":"B1","K0007":2,"K0008":7},{"K0001":2,"K0002":0,"K0004":"12.03.26","K0006":"B1","K0007":3,"K0008":7},{"K0001":3,"K0002":0,"K0004":"12.03.26","K0006":"B1","K0007":3,"K0008":7}]`,
		true:  `[{"K0001":1,"K0002":0,"K0004":"12.03.26","K0006":"B1","K0007":2,"K0008":7},{"K0001":2,"K0002":0,"K0007":3,"K0008":7},{"K0001":3,"K0002":0,"K0007":3,"K0008":7}]`,
	} {
		r := newReader()
		r.clearEmpty = clear
		if err := r.read("input", v(text)); err != nil {
			t.Fatal(err)
		}
		doc, _ := r.finish()
		check(t, doc, 1, want)
		if len(r.diagnostics) != 1 || r.diagnostics[0].Code != "empty_position" || r.diagnostics[0].Line != 7 {
			t.Errorf("diagnostics %+v", r.diagnostics)
		}
	}
}

func FuzzRead(f *testing.F) {
	f.Add(v(head2 + "1¶0¶d¶1¶#b¤2\r\n"))
	f.Add("K0100 1\nK0020/1 1\nK0021/1 1\nK0002/0/1 3\n")
	f.Fuzz(func(t *testing.T, text string) {
		r := newReader()
		if r.read("input", text) != nil {
			return
		}
		if doc, err := r.finish(); err == nil {
			encode(doc, "fields", dateRule{"auto", "dmy"})
			encode(doc, "lines", dateRule{"auto", "dmy"})
		}
	})
}
