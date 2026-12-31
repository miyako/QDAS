package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// K0100 bounds memory use before any characteristic data has been seen.
const maxCharacteristics = 100000

var fieldLine = regexp.MustCompile(`^(K\d{4})((?:/\d+)*)(?:[ \t](.*))?$`)

type reader struct {
	doc         *Document
	partFields  Fields // K1xxx/0 applies to every part, including later ones
	currentPart int
	round       map[int]bool     // characteristics valued in the current measurement round
	carry       []map[string]any // per-characteristic carry-over for compact lines
	diagnostics []Diagnostic
	dates       dateRule
	clearEmpty  bool // an empty position ends carry-over instead of continuing it
	emptyLine   int  // first line where that choice mattered
	emptyCount  int
	source      string
	line        int
	key         string
}

func newReader() *reader {
	return &reader{
		doc:        &Document{Header: Fields{}, Parts: []*Part{}, Characteristics: []*Characteristic{}, Records: []Record{}},
		partFields: Fields{}, currentPart: 1, round: map[int]bool{},
		dates: dateRule{order: "auto"},
	}
}

func (r *reader) fail(exit int, code, format string, args ...any) *Failure {
	f := fail(exit, code, format, args...)
	f.Source, f.Line, f.Key = r.source, r.line, r.key
	return f
}

func (r *reader) malformed(format string, args ...any) *Failure {
	return r.fail(4, "malformed", format, args...)
}

func (r *reader) note(code, format string, args ...any) {
	r.diagnostics = append(r.diagnostics, Diagnostic{Code: code, Message: fmt.Sprintf(format, args...), Line: r.line})
}

func (r *reader) read(source, text string) *Failure {
	r.source = source
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	for i, line := range strings.Split(text, "\n") {
		r.line, r.key = i+1, ""
		// Only blanks are trimmed: strings.TrimSpace leaves 0x0F and 0x14 alone.
		if strings.TrimSpace(line) == "" {
			continue
		}
		var err *Failure
		if match := fieldLine.FindStringSubmatch(line); match != nil {
			r.key = match[1] + match[2]
			err = r.field(match[1], match[2], match[3])
		} else if strings.HasPrefix(line, "K") {
			err = r.malformed("expected Knnnn[/index] followed by a blank and a value")
		} else {
			err = r.valueLine(line)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) field(key, suffix, value string) *Failure {
	number, _ := strconv.Atoi(key[1:])
	var indexes []int
	for _, part := range strings.Split(suffix, "/")[1:] {
		index, err := strconv.Atoi(part)
		if err != nil {
			return r.malformed("index is out of range")
		}
		indexes = append(indexes, index)
	}
	if number == 100 {
		count, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || count < 1 {
			return r.malformed("K0100 must be a positive number of characteristics")
		}
		if count > maxCharacteristics {
			return r.fail(6, "resource_limit", "K0100 exceeds %d characteristics", maxCharacteristics)
		}
		if len(r.doc.Characteristics) > 0 {
			return r.fail(5, "unsupported", "a second K0100 (several data sets in one file) is not supported")
		}
		r.doc.Header[key] = strconv.Itoa(count)
		for i := 1; i <= count; i++ {
			r.doc.Characteristics = append(r.doc.Characteristics,
				&Characteristic{Index: i, Part: 1, Fields: Fields{}, Measurements: []Measurement{}})
			r.carry = append(r.carry, map[string]any{})
		}
		return nil
	}
	if number > 100 && number < 200 {
		r.doc.Header[key] = value
		return nil
	}
	if len(r.doc.Characteristics) == 0 {
		return r.malformed("K0100 must come before any other data")
	}
	switch {
	case number < 100:
		return r.valueField(key, indexes, value)
	case number == 999, number >= 1000 && number < 2000:
		if len(indexes) > 1 {
			break
		}
		index := 1
		if len(indexes) == 1 {
			index = indexes[0]
		}
		if index == 0 {
			r.partFields[key] = value
			for _, part := range r.doc.Parts {
				part.Fields[key] = value
			}
			return nil
		}
		if index > len(r.doc.Characteristics)+len(r.doc.Parts) {
			return r.malformed("part index %d is not plausible for this file", index)
		}
		r.currentPart = index
		r.part(index).Fields[key] = value
		return nil
	case number >= 2000 && number < 3000, number >= 8000 && number < 9000:
		if len(indexes) > 1 {
			break
		}
		if len(indexes) == 0 { // K2001 1.0¤1.2¤1.3
			values := strings.Split(value, sepCharacteristic)
			if len(values) > len(r.doc.Characteristics) {
				return r.malformed("%d values for %d characteristics", len(values), len(r.doc.Characteristics))
			}
			for i, v := range values {
				r.assign(i, key, v)
			}
			return nil
		}
		if indexes[0] == 0 {
			for _, c := range r.doc.Characteristics {
				c.Fields[key] = value
			}
			return nil
		}
		if indexes[0] > len(r.doc.Characteristics) {
			return r.malformed("characteristic %d exceeds K0100 (%d)", indexes[0], len(r.doc.Characteristics))
		}
		r.assign(indexes[0]-1, key, value)
		return nil
	}
	r.doc.Records = append(r.doc.Records, Record{Key: r.key, Value: value})
	return nil
}

func (r *reader) assign(index int, key, value string) {
	c := r.doc.Characteristics[index]
	c.Fields[key], c.Part = value, r.currentPart
}

func (r *reader) part(index int) *Part {
	for len(r.doc.Parts) < index {
		fields := Fields{}
		for key, value := range r.partFields {
			fields[key] = value
		}
		r.doc.Parts = append(r.doc.Parts, &Part{Index: len(r.doc.Parts) + 1, Fields: fields})
	}
	return r.doc.Parts[index-1]
}

// convert turns file text into the JSON value for one K0xxx field.
func (r *reader) convert(key, text string) (any, *Failure) {
	rule := valueFields[key] // unknown K0xxx fields stay verbatim Text
	if rule.kind == kindText {
		return text, nil
	}
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	parse := normalizeInteger
	if rule.kind == kindReal {
		parse = normalizeNumber
	}
	number, ok := parse(text)
	if !ok {
		return nil, r.malformed("%s is not numeric: %q", key, text)
	}
	return number, nil
}

func (r *reader) valueField(key string, indexes []int, text string) *Failure {
	count := len(r.doc.Characteristics)
	starts := key == "K0001" || key == "K0020" || key == "K0021"
	if len(indexes) > 2 {
		return r.fail(5, "unsupported", "study keys (characteristic/0/part/trial/operator) are not supported")
	}
	if len(indexes) == 0 { // K0001 19.8¤50.2
		values := strings.Split(text, sepCharacteristic)
		if len(values) > count {
			return r.malformed("%d values for %d characteristics", len(values), count)
		}
		for i, v := range values {
			if err := r.set(i, key, v, starts); err != nil {
				return err
			}
		}
		return nil
	}
	index := indexes[0]
	if index > count {
		return r.malformed("characteristic %d exceeds K0100 (%d)", index, count)
	}
	if index == 0 && starts {
		return r.malformed("%s/0 is not allowed", key)
	}
	if len(indexes) == 2 { // K0006/0/1: characteristic, value number
		if starts {
			return r.fail(5, "unsupported", "measured values with an explicit value number are not supported")
		}
		found := false
		for i, c := range r.doc.Characteristics {
			if (index == 0 || index == i+1) && indexes[1] >= 1 && indexes[1] <= len(c.Measurements) {
				value, err := r.convert(key, text)
				if err != nil {
					return err
				}
				c.Measurements[indexes[1]-1][key] = value
				found = true
			}
		}
		if !found {
			return r.malformed("no measured value number %d", indexes[1])
		}
		return nil
	}
	if index > 0 {
		return r.set(index-1, key, text, starts)
	}
	if len(r.round) == 0 {
		return r.malformed("%s has no measured value above it", key)
	}
	for i := range r.round { // additional data for every value of this round
		if err := r.set(i, key, text, false); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) set(i int, key, text string, starts bool) *Failure {
	value, err := r.convert(key, text)
	if err != nil {
		return err
	}
	if value == nil && !starts {
		return nil
	}
	if key == "K0006" { // "#" is notation, never part of a batch number
		if value = strings.TrimPrefix(text, "#"); value == "" {
			return nil
		}
	}
	c := r.doc.Characteristics[i]
	last := len(c.Measurements) - 1
	if key == "K0021" {
		if last < 0 {
			return r.malformed("K0021 must follow K0020")
		}
		if _, ok := c.Measurements[last]["K0020"]; !ok {
			return r.malformed("K0021 must follow K0020")
		}
		if _, ok := c.Measurements[last]["K0021"]; ok {
			return r.malformed("K0021 must follow K0020")
		}
		c.Measurements[last][key] = value
		return nil
	}
	if starts {
		if r.round[i] {
			r.round = map[int]bool{}
		}
		r.round[i] = true
		c.Measurements = append(c.Measurements, Measurement{key: value})
		return nil
	}
	if last < 0 {
		return r.malformed("%s has no measured value above it", key)
	}
	c.Measurements[last][key] = value
	return nil
}

// valueLine reads the compact form: one measurement of every characteristic.
func (r *reader) valueLine(line string) *Failure {
	if len(r.doc.Characteristics) == 0 {
		return r.malformed("K0100 must come before any other data")
	}
	r.round = map[int]bool{}
	cells := strings.Split(line, sepCharacteristic)
	if len(cells) > len(r.doc.Characteristics) {
		return r.malformed("%d values for %d characteristics", len(cells), len(r.doc.Characteristics))
	}
	if len(cells) < len(r.doc.Characteristics) {
		r.note("short_value_line", "%d values for %d characteristics; the rest were read as null", len(cells), len(r.doc.Characteristics))
	}
	for i, c := range r.doc.Characteristics {
		text := ""
		if i < len(cells) {
			text = cells[i]
		}
		keys := append([]string{"K0001"}, lineOrder...)
		if c.counted() {
			keys = append([]string{"K0020", "K0021"}, lineOrder...)
		}
		fields := strings.Split(text, sepAdditional)
		if len(fields) > len(keys) {
			return r.malformed("characteristic %d has %d fields, at most %d are defined", i+1, len(fields), len(keys))
		}
		m := Measurement{}
		state := r.carry[i]
		for position, key := range keys {
			field := ""
			if position < len(fields) {
				field = fields[position]
			}
			empty := strings.TrimSpace(field) == ""
			if _, active := state[key]; active && empty && position < len(fields) {
				if r.emptyCount++; r.emptyLine == 0 {
					r.emptyLine = r.line
				}
				if r.clearEmpty {
					delete(state, key)
				}
			}
			switch {
			case key == "K0001" || key == "K0020" || key == "K0021":
				value, err := r.convert(key, field)
				if err != nil {
					return err
				}
				m[key] = value
			case carried[key]:
				if !empty {
					value, err := r.convert(key, field)
					if err != nil {
						return err
					}
					if key == "K0006" {
						value = strings.TrimPrefix(field, "#")
					}
					if value == "" || value == json.Number("0") {
						delete(state, key) // "#" and "0" cancel carry-over
					} else {
						state[key] = value
					}
				}
				if value, ok := state[key]; ok {
					m[key] = value
				}
			case empty, key == "K0005" && strings.TrimSpace(field) == "0":
				// attribute, events and process parameters are never carried over
			default:
				value, err := r.convert(key, field)
				if err != nil {
					return err
				}
				m[key] = value
			}
		}
		c.Measurements = append(c.Measurements, m)
	}
	return nil
}

func (r *reader) finish() (*Document, *Failure) {
	r.line, r.key = 0, ""
	if len(r.doc.Characteristics) == 0 {
		return nil, r.malformed("K0100 is missing")
	}
	if len(r.partFields) > 0 || len(r.doc.Parts) == 0 {
		r.part(1)
	}
	used := map[int]bool{}
	for _, c := range r.doc.Characteristics {
		c.MeasurementCount = len(c.Measurements)
		for _, m := range c.Measurements {
			// An omitted attribute means 0 (valid). A missing value gets none.
			if _, ok := m["K0002"]; !ok && (m["K0001"] != nil || m["K0020"] != nil) {
				m["K0002"] = json.Number("0")
			}
		}
		used[c.Part] = true
		r.require(fmt.Sprintf("characteristic %d", c.Index), c.Fields, "K2001", "K2002")
	}
	r.resolveDates()
	if r.emptyCount > 0 {
		treatment := "kept the previous value"
		if r.clearEmpty {
			treatment = "cleared the previous value"
		}
		r.line = r.emptyLine
		r.note("empty_position", "%d empty positions %s; the manual does not define them, see option empty-position", r.emptyCount, treatment)
		r.line = 0
	}
	for _, part := range r.doc.Parts {
		r.require(fmt.Sprintf("part %d", part.Index), part.Fields, "K1001", "K1002")
		if _, declared := part.Fields["K0999"]; !used[part.Index] && !declared {
			r.note("part_assignment", "part %d received no characteristics; parts are assigned by position in the file", part.Index)
		}
	}
	return r.doc, nil
}

func (r *reader) require(owner string, fields Fields, keys ...string) {
	for _, key := range keys {
		if fields[key] == "" {
			r.note("missing_field", "%s has no %s", owner, key)
		}
	}
}

// resolveDates adds dateTime beside the verbatim K0004.
func (r *reader) resolveDates() {
	type resolved struct {
		iso     string
		assumed bool
	}
	cache := map[string]resolved{}
	unread, assumed := 0, 0
	firstUnread, firstAssumed := "", ""
	for _, c := range r.doc.Characteristics {
		for _, m := range c.Measurements {
			text, _ := m["K0004"].(string)
			if text == "" {
				continue
			}
			date, known := cache[text]
			if !known {
				t, _, assumption, ok := r.dates.parse(text)
				if ok {
					date = resolved{t.Format(isoLayout), assumption}
				}
				cache[text] = date
			}
			if date.iso == "" {
				if unread++; firstUnread == "" {
					firstUnread = text
				}
				continue
			}
			if date.assumed {
				if assumed++; firstAssumed == "" {
					firstAssumed = text
				}
			}
			m["dateTime"] = date.iso
		}
	}
	if unread > 0 {
		r.note("date_unparsed", "%d dates have no dateTime, first %q; option date-order may help", unread, firstUnread)
	}
	if assumed > 0 {
		r.note("date_order_assumed", "%d dates use a notation the manual does not define, first %q; read as %s", assumed, firstAssumed, r.dates.fallback)
	}
}
