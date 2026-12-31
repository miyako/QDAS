package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Separators used inside value lines and in unindexed K-field lists.
const (
	sepCharacteristic = "\x0f" // SI, printed as ¤ in the Q-DAS manual
	sepAdditional     = "\x14" // DC4, printed as ¶ in the Q-DAS manual
)

// Fields maps a K-key to its verbatim text. JSON numbers are accepted on input.
type Fields map[string]string

func (f *Fields) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*f = Fields{}
	for key, value := range raw {
		text, err := scalarText(value)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		(*f)[key] = text
	}
	return nil
}

func scalarText(raw json.RawMessage) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '"' {
		var text string
		err := json.Unmarshal(raw, &text)
		return text, err
	}
	if len(raw) > 0 && (raw[0] == '-' || raw[0] >= '0' && raw[0] <= '9') {
		return string(raw), nil
	}
	return "", fmt.Errorf("expected Text or Number, got %s", raw)
}

// Document is the JSON model shared by read and write.
type Document struct {
	Header          Fields            `json:"header"`
	Parts           []*Part           `json:"parts"`
	Characteristics []*Characteristic `json:"characteristics"`
	Records         []Record          `json:"records"`
}

type Part struct {
	Index  int    `json:"index"`
	Fields Fields `json:"fields"`
}

type Characteristic struct {
	Index            int           `json:"index"`
	Part             int           `json:"part"`
	Fields           Fields        `json:"fields"`
	MeasurementCount int           `json:"measurementCount"`
	Measurements     []Measurement `json:"measurements"`
}

// counted reports characteristics whose value is the pair K0020/K0021:
// attribute (1), error type (5) and error log sheet (6).
func (c *Characteristic) counted() bool {
	switch strings.TrimSpace(c.Fields["K2004"]) {
	case "1", "5", "6":
		return true
	}
	return false
}

// Record is a line this component carries without interpreting (catalogues,
// structure, test plan). Key includes its index suffix, e.g. "K5112/2".
type Record struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func (r *Record) UnmarshalJSON(data []byte) error {
	var raw struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&raw); err != nil {
		return err
	}
	text, err := scalarText(raw.Value)
	r.Key, r.Value = raw.Key, text
	return err
}

// Measurement holds value fields by K-key: json.Number, string, or nil for a
// missing measured value.
type Measurement map[string]any

// Diagnostic reports something tolerated, never silently dropped.
type Diagnostic struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
}

// Failure is the CLI's structured error.
type Failure struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Source   string `json:"source,omitempty"` // "input" or "values"
	Line     int    `json:"line,omitempty"`
	Key      string `json:"key,omitempty"`
	Path     string `json:"path,omitempty"` // location inside a JSON document
	Argument string `json:"argument,omitempty"`
	exit     int
}

func (f *Failure) Error() string { return f.Message }

func fail(exit int, code, format string, args ...any) *Failure {
	return &Failure{Code: code, Message: fmt.Sprintf(format, args...), exit: exit}
}

type kind int

const (
	kindText kind = iota
	kindInteger
	kindReal
)

type additional struct {
	kind   kind
	length int // maximum characters for text; 0 = not limited by the manual
}

// valueFields lists the K0xxx value fields in the manual's appendix.
var valueFields = map[string]additional{
	"K0001": {kindReal, 0},
	"K0002": {kindInteger, 0}, "K0004": {kindText, 0}, "K0005": {kindText, 0},
	"K0006": {kindText, 20}, "K0007": {kindInteger, 0}, "K0008": {kindInteger, 0},
	"K0009": {kindText, 255}, "K0010": {kindInteger, 0}, "K0011": {kindText, 0},
	"K0012": {kindInteger, 0}, "K0014": {kindText, 100}, "K0015": {kindInteger, 0},
	"K0016": {kindText, 30}, "K0017": {kindText, 30},
	"K0020": {kindInteger, 0}, "K0021": {kindInteger, 0},
	"K0053": {kindText, 20}, "K0054": {kindText, 30}, "K0055": {kindText, 80},
	"K0056": {kindText, 80}, "K0057": {kindText, 80}, "K0058": {kindText, 80},
	"K0059": {kindText, 30}, "K0060": {kindText, 30},
	"K0061": {kindInteger, 0}, "K0062": {kindInteger, 0}, "K0063": {kindInteger, 0},
	"K0080": {kindText, 64}, "K0081": {kindInteger, 0}, "K0097": {kindText, 0},
}

// lineOrder is the fixed position of additional data in a compact value line,
// after the measured value (K0001) or the pair K0020, K0021.
var lineOrder = []string{"K0002", "K0004", "K0005", "K0006", "K0007", "K0008", "K0010", "K0011", "K0012"}

// carried fields keep their last value on later compact lines until replaced.
var carried = map[string]bool{"K0004": true, "K0006": true, "K0007": true, "K0008": true, "K0010": true, "K0012": true}

// normalizeNumber converts Q-DAS decimal text (dot or comma) to a JSON number,
// keeping every digit that was written.
func normalizeNumber(text string) (json.Number, bool) {
	s := strings.Replace(strings.TrimSpace(text), ",", ".", 1)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	} else {
		s = strings.TrimPrefix(s, "+")
	}
	exponent := ""
	if at := strings.IndexAny(s, "eE"); at >= 0 {
		s, exponent = s[:at], "e"+s[at+1:]
	}
	whole, fraction, dotted := strings.Cut(s, ".")
	if whole == "" && fraction == "" {
		return "", false
	}
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	if dotted && fraction != "" {
		whole += "." + fraction
	}
	result := sign + whole + exponent
	if !json.Valid([]byte(result)) {
		return "", false
	}
	if _, err := strconv.ParseFloat(result, 64); err != nil {
		return "", false
	}
	return json.Number(result), true
}

func normalizeInteger(text string) (json.Number, bool) {
	number, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil {
		return "", false
	}
	return json.Number(strconv.FormatInt(number, 10)), true
}
