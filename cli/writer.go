package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

var plainKey = regexp.MustCompile(`^K\d{4}$`)
var recordKey = regexp.MustCompile(`^K[3-79]\d{3}(/\d+)*$|^K[28]\d{3}(/\d+){2,}$|^K1\d{3}(/\d+){2,}$|^K0[2-9]\d\d(/\d+)*$`)

func invalid(path, format string, args ...any) *Failure {
	f := fail(4, "invalid_document", format, args...)
	f.Path = path
	return f
}

func parseDocument(data []byte) (*Document, *Failure) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(data) {
		return nil, invalid("", "document is not UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	doc := &Document{}
	if err := decoder.Decode(doc); err != nil {
		return nil, invalid("", "%v", err)
	}
	if decoder.More() {
		return nil, invalid("", "document must be one JSON object")
	}
	return doc, nil
}

func checkText(path, text string) *Failure {
	for _, r := range text {
		if r < 0x20 {
			return invalid(path, "control character U+%04X would break the file structure", r)
		}
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func validateFields(path string, fields Fields, allowed func(int) bool, required ...string) *Failure {
	for _, key := range sortedKeys(fields) {
		number := -1
		if plainKey.MatchString(key) {
			number, _ = strconv.Atoi(key[1:])
		}
		if !allowed(number) {
			return invalid(path+"."+key, "key does not belong here")
		}
		if err := checkText(path+"."+key, fields[key]); err != nil {
			return err
		}
	}
	for _, key := range required {
		if fields[key] == "" {
			return invalid(path+"."+key, "required field is missing")
		}
	}
	return nil
}

// fileText converts one JSON measurement value to file text; ok=false is null.
func fileText(path, key string, value any) (string, bool, *Failure) {
	rule := valueFields[key]
	var text string
	switch v := value.(type) {
	case nil:
		return "", false, nil
	case json.Number:
		text = v.String()
	case string:
		text = v
		if rule.kind != kindText {
			return "", false, invalid(path, "expected a Number")
		}
	default:
		return "", false, invalid(path, "expected Text or Number")
	}
	switch rule.kind {
	case kindText:
		if err := checkText(path, text); err != nil {
			return "", false, err
		}
		if key == "K0006" && strings.Contains(text, "#") {
			return "", false, invalid(path, "a batch number must not contain #")
		}
		if rule.length > 0 && utf8.RuneCountInString(text) > rule.length {
			return "", false, invalid(path, "longer than %d characters", rule.length)
		}
	case kindInteger:
		number, err := strconv.ParseFloat(text, 64)
		if err != nil || number != math.Trunc(number) || math.Abs(number) > math.MaxInt32 {
			return "", false, invalid(path, "expected a 32-bit integer")
		}
		text = strconv.FormatInt(int64(number), 10)
	case kindReal:
		number, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return "", false, invalid(path, "number is out of range")
		}
		if len(text) > 22 { // K0001 holds at most 22 characters
			text = strconv.FormatFloat(number, 'g', -1, 64)
		}
		if len(text) > 22 {
			text = strconv.FormatFloat(number, 'g', 15, 64)
		}
	}
	return text, true, nil
}

// row is a validated measurement: file text by key.
type row map[string]string

func validateRow(path string, c *Characteristic, m Measurement, dates dateRule) (row, *Failure) {
	out := row{}
	date, err := dates.writeDate(path, m)
	if err != nil {
		return nil, err
	}
	if date != "" {
		out["K0004"] = date
	}
	for _, key := range sortedKeys(m) {
		if key == "K0004" || key == "dateTime" {
			continue
		}
		if _, known := valueFields[key]; !known {
			return nil, invalid(path+"."+key, "unknown value field")
		}
		text, ok, err := fileText(path+"."+key, key, m[key])
		if err != nil {
			return nil, err
		}
		if ok {
			out[key] = text
		}
	}
	keys, wrong := []string{"K0001"}, []string{"K0020", "K0021"}
	if c.counted() {
		keys, wrong = wrong, keys
	}
	for _, key := range wrong {
		if _, ok := out[key]; ok {
			return nil, invalid(path+"."+key, "not used by characteristic type K2004=%q", c.Fields["K2004"])
		}
	}
	missing := 0
	for _, key := range keys {
		if _, ok := out[key]; !ok {
			missing++
		}
	}
	if missing > 0 {
		if missing != len(keys) {
			return nil, invalid(path, "K0020 and K0021 must be given together")
		}
		// The manual's placeholder for a value not measured: 0 with attribute 255.
		for _, key := range keys {
			out[key] = "0"
		}
		if out["K0002"] == "" || out["K0002"] == "0" {
			out["K0002"] = "255"
		}
	}
	return out, nil
}

// encode renders the descriptive part (DFD) and the values (DFX) separately.
func encode(doc *Document, layout string, dates dateRule) (description, values string, err *Failure) {
	if len(doc.Characteristics) == 0 {
		return "", "", invalid("characteristics", "at least one characteristic is required")
	}
	if len(doc.Characteristics) > maxCharacteristics {
		return "", "", fail(6, "resource_limit", "more than %d characteristics", maxCharacteristics)
	}
	if len(doc.Parts) == 0 {
		return "", "", invalid("parts", "at least one part is required")
	}
	var d strings.Builder
	emit := func(key, value string) { d.WriteString(key + " " + value + "\r\n") }

	// K0100 always comes from the data, never from the caller.
	emit("K0100", strconv.Itoa(len(doc.Characteristics)))
	if err := validateFields("header", doc.Header, func(n int) bool { return n >= 100 && n < 200 }); err != nil {
		return "", "", err
	}
	for _, key := range sortedKeys(doc.Header) {
		if key != "K0100" {
			emit(key, doc.Header[key])
		}
	}
	for i, part := range doc.Parts {
		path := fmt.Sprintf("parts[%d]", i)
		if part == nil {
			return "", "", invalid(path, "expected an Object")
		}
		if part.Index != 0 && part.Index != i+1 {
			return "", "", invalid(path+".index", "expected %d; order defines the index", i+1)
		}
		if err := validateFields(path+".fields", part.Fields, func(n int) bool { return n == 999 || n >= 1000 && n < 2000 }, "K1001", "K1002"); err != nil {
			return "", "", err
		}
	}
	rows := make([][]row, len(doc.Characteristics))
	previous, longest := 1, 0
	for i, c := range doc.Characteristics {
		path := fmt.Sprintf("characteristics[%d]", i)
		if c == nil {
			return "", "", invalid(path, "expected an Object")
		}
		if c.Index != 0 && c.Index != i+1 {
			return "", "", invalid(path+".index", "expected %d; order defines the index", i+1)
		}
		if c.Part == 0 {
			c.Part = 1
		}
		if c.Part < previous || c.Part > len(doc.Parts) {
			return "", "", invalid(path+".part", "characteristics must be grouped by part, in part order")
		}
		previous = c.Part
		if err := validateFields(path+".fields", c.Fields, func(n int) bool { return n >= 2000 && n < 3000 || n >= 8000 && n < 9000 }, "K2001", "K2002"); err != nil {
			return "", "", err
		}
		for j, m := range c.Measurements {
			r, err := validateRow(fmt.Sprintf("%s.measurements[%d]", path, j), c, m, dates)
			if err != nil {
				return "", "", err
			}
			rows[i] = append(rows[i], r)
		}
		longest = max(longest, len(rows[i]))
	}
	// A characteristic belongs to the part block above it.
	for p, part := range doc.Parts {
		for _, key := range sortedKeys(part.Fields) {
			emit(fmt.Sprintf("%s/%d", key, p+1), part.Fields[key])
		}
		for i, c := range doc.Characteristics {
			if c.Part == p+1 {
				for _, key := range sortedKeys(c.Fields) {
					emit(fmt.Sprintf("%s/%d", key, i+1), c.Fields[key])
				}
			}
		}
	}
	for i, record := range doc.Records {
		path := fmt.Sprintf("records[%d]", i)
		if !recordKey.MatchString(record.Key) {
			return "", "", invalid(path+".key", "%q does not belong in records", record.Key)
		}
		if err := checkText(path+".value", record.Value); err != nil {
			return "", "", err
		}
		emit(record.Key, record.Value)
	}
	if layout == "lines" {
		values, err = encodeLines(doc, rows, longest)
	} else {
		values = encodeFields(doc, rows, longest)
	}
	return d.String(), values, err
}

// encodeFields writes K0001/n followed directly by its additional data.
func encodeFields(doc *Document, rows [][]row, longest int) string {
	var b strings.Builder
	for j := 0; j < longest; j++ {
		for i := range doc.Characteristics {
			if j >= len(rows[i]) {
				continue
			}
			lead := []string{"K0001"}
			if doc.Characteristics[i].counted() {
				lead = []string{"K0020", "K0021"}
			}
			for _, key := range lead {
				fmt.Fprintf(&b, "%s/%d %s\r\n", key, i+1, rows[i][j][key])
			}
			for _, key := range sortedKeys(rows[i][j]) {
				if key != "K0001" && key != "K0020" && key != "K0021" {
					fmt.Fprintf(&b, "%s/%d %s\r\n", key, i+1, rows[i][j][key])
				}
			}
		}
	}
	return b.String()
}

// encodeLines writes one line per measurement round and cancels carry-over
// explicitly whenever a field disappears.
func encodeLines(doc *Document, rows [][]row, longest int) (string, *Failure) {
	inLine := map[string]bool{"K0001": true, "K0020": true, "K0021": true}
	for _, key := range lineOrder {
		inLine[key] = true
	}
	active := make([]map[string]bool, len(rows))
	for i := range rows {
		active[i] = map[string]bool{}
		if len(rows[i]) != longest {
			f := fail(5, "unsupported", "layout lines needs the same number of measurements for every characteristic; use layout fields")
			f.Path = fmt.Sprintf("characteristics[%d].measurements", i)
			return "", f
		}
	}
	var b strings.Builder
	for j := 0; j < longest; j++ {
		for i, c := range doc.Characteristics {
			path := fmt.Sprintf("characteristics[%d].measurements[%d]", i, j)
			r := rows[i][j]
			for _, key := range sortedKeys(r) {
				if !inLine[key] {
					f := fail(5, "unsupported", "%s has no position in a compact value line; use layout fields", key)
					f.Path = path + "." + key
					return "", f
				}
			}
			cells := []string{r["K0001"]}
			if c.counted() {
				cells = []string{r["K0020"], r["K0021"]}
			}
			last := -1
			for position, key := range lineOrder {
				if _, ok := r[key]; ok || active[i][key] {
					last = position
				}
			}
			for _, key := range lineOrder[:last+1] {
				text, ok := r[key]
				ok = ok && text != ""
				switch {
				case ok && key == "K0006":
					text = "#" + text
				case ok:
				case key == "K0004" && active[i][key]:
					f := fail(5, "unsupported", "a date cannot be cancelled in compact value lines; use layout fields")
					f.Path = path + ".K0004"
					return "", f
				case key == "K0004", key == "K0011":
					text = ""
				case key == "K0006":
					text = "#"
				default:
					text = "0"
				}
				if carried[key] {
					active[i][key] = ok && text != "0"
				}
				cells = append(cells, text)
			}
			if i > 0 {
				b.WriteString(sepCharacteristic)
			}
			b.WriteString(strings.Join(cells, sepAdditional))
		}
		b.WriteString("\r\n")
	}
	return b.String(), nil
}
