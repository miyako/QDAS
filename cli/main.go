// qdas-cli converts between Q-DAS ASCII Transfer Format files and JSON.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const usage = "commands: read, inspect, write, place, capabilities, --version; see README.md"

const version = "21.0.0"

const defaultMaxInput = 64 << 20

func usageError(format string, args ...any) *Failure {
	return fail(2, "invalid_arguments", "%s; %s", fmt.Sprintf(format, args...), usage)
}

func main() {
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "--version" {
		fmt.Printf("{\"protocol\":1,\"version\":%q}\n", version)
		return
	}
	if len(args) == 1 && args[0] == "capabilities" {
		respond(os.Stdout, map[string]any{"protocol": 1,
			"encodings": choices["encoding"],
			"layouts":   choices["layout"], "dateOrders": choices["date-order"], "emptyPositions": choices["empty-position"],
			"valueFields": sortedKeys(valueFields), "lineOrder": lineOrder})
		return
	}
	payload, err := run(args)
	if err != nil {
		respond(os.Stderr, map[string]any{"protocol": 1, "error": err})
		os.Exit(err.exit)
	}
	respond(os.Stdout, payload)
}

func respond(w io.Writer, value any) {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		os.Exit(3)
	}
}

// choices lists the options that accept a fixed set of words.
var choices = map[string][]string{
	"encoding":           {"auto", "windows-1252", "utf-8", "utf-16le", "utf-16be"},
	"layout":             {"fields", "lines"},
	"date-order":         {"auto", "dmy", "mdy", "ymd"},
	"default-date-order": {"dmy", "mdy", "ymd"},
	"empty-position":     {"carry", "clear"},
}

var allowed = map[string]map[string]bool{ // option -> takes a value
	"read":    {"input": true, "values": true, "encoding": true, "max-input-bytes": true, "date-order": true, "default-date-order": true, "empty-position": true},
	"inspect": {"input": true, "values": true, "encoding": true, "max-input-bytes": true, "date-order": true, "default-date-order": true, "empty-position": true},
	"write":   {"document": true, "output": true, "values": true, "layout": true, "encoding": true, "date-order": true, "default-date-order": true, "overwrite": false},
	"place":   {"source": true, "values-source": true, "output": true, "values": true, "overwrite": false},
}

func run(args []string) (any, *Failure) {
	for _, arg := range args {
		if !utf8.ValidString(arg) {
			return nil, usageError("arguments must be UTF-8")
		}
	}
	if len(args) == 0 || allowed[args[0]] == nil {
		return nil, usageError("missing or unknown command")
	}
	command, options := args[0], map[string]string{}
	for i := 1; i < len(args); i++ {
		name, isOption := strings.CutPrefix(args[i], "--")
		takesValue, known := allowed[command][name]
		if !isOption || !known {
			failure := usageError("unknown argument")
			failure.Argument = args[i]
			return nil, failure
		}
		if _, repeated := options[name]; repeated {
			return nil, usageError("repeated --%s", name)
		}
		options[name] = "true"
		if takesValue {
			if i++; i == len(args) || args[i] == "" {
				return nil, usageError("--%s needs a value", name)
			}
			options[name] = args[i]
		}
	}
	for name, words := range choices {
		value, given := options[name]
		if given && !slices.Contains(words, value) {
			return nil, usageError("--%s must be one of %s", name, strings.Join(words, ", "))
		}
		if !given && name != "default-date-order" {
			options[name] = words[0]
		}
	}
	switch command {
	case "write":
		return write(options)
	case "place":
		return place(options)
	}
	return read(options, command == "inspect")
}

func load(source, path string, limit int64) ([]byte, *Failure) {
	failure := func(err error) *Failure {
		f := fail(3, "io", "%v", err)
		f.Source = source
		return f
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, failure(err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, failure(err)
	}
	if int64(len(data)) > limit {
		f := fail(6, "resource_limit", "file exceeds %d bytes", limit)
		f.Source = source
		return nil, f
	}
	return data, nil
}

func read(options map[string]string, summary bool) (any, *Failure) {
	if options["input"] == "" {
		return nil, usageError("--input is required")
	}
	limit := int64(defaultMaxInput)
	if text := options["max-input-bytes"]; text != "" {
		value, err := strconv.ParseInt(text, 10, 64)
		if err != nil || value < 1 || value > 1<<40 {
			return nil, usageError("--max-input-bytes must be a positive integer")
		}
		limit = value
	}
	r, encoding := newReader(), ""
	r.diagnostics = []Diagnostic{}
	r.dates = dateRule{options["date-order"], options["default-date-order"]}
	r.clearEmpty = options["empty-position"] == "clear"
	for _, source := range []string{"input", "values"} {
		if options[source] == "" {
			continue
		}
		data, err := load(source, options[source], limit)
		if err != nil {
			return nil, err
		}
		text, used, notes, err := decodeText(data, options["encoding"])
		if err != nil {
			err.Source = source
			return nil, err
		}
		if encoding == "" {
			encoding = used
		}
		r.diagnostics = append(r.diagnostics, notes...)
		if err := r.read(source, text); err != nil {
			return nil, err
		}
	}
	doc, err := r.finish()
	if err != nil {
		return nil, err
	}
	if summary {
		for _, c := range doc.Characteristics {
			c.Measurements = []Measurement{}
		}
	}
	return struct {
		Protocol    int          `json:"protocol"`
		Document    *Document    `json:"document"`
		Encoding    string       `json:"encoding"`
		Diagnostics []Diagnostic `json:"diagnostics"`
	}{1, doc, encoding, r.diagnostics}, nil
}

func write(options map[string]string) (any, *Failure) {
	if options["document"] == "" || options["output"] == "" {
		return nil, usageError("--document and --output are required")
	}
	if err := checkNames(options["output"], options["values"]); err != nil {
		return nil, err
	}
	dates := dateRule{options["date-order"], options["default-date-order"]}
	if dates.fallback == "" {
		dates.fallback = "dmy"
	}
	data, err := load("document", options["document"], 4*defaultMaxInput)
	if err != nil {
		return nil, err
	}
	doc, err := parseDocument(data)
	if err != nil {
		return nil, err
	}
	description, values, err := encode(doc, options["layout"], dates)
	if err != nil {
		return nil, err
	}
	texts := []string{description + values}
	if options["values"] != "" {
		texts = []string{description, values}
	}
	contents, encoding, total := make([][]byte, len(texts)), "ascii", 0
	for i, text := range texts {
		content, used, err := encodeText(text, options["encoding"])
		if err != nil {
			return nil, err
		}
		contents[i], total = content, total+len(content)
		if used != "ascii" {
			encoding = used
		}
	}
	if err := publish(options, contents); err != nil {
		return nil, err
	}
	measurements := 0
	for _, c := range doc.Characteristics {
		measurements += len(c.Measurements)
	}
	return struct {
		Protocol        int    `json:"protocol"`
		Layout          string `json:"layout"`
		Encoding        string `json:"encoding"`
		Bytes           int    `json:"bytes"`
		Characteristics int    `json:"characteristics"`
		Measurements    int    `json:"measurements"`
	}{1, options["layout"], encoding, total, len(doc.Characteristics), measurements}, nil
}

func checkNames(output, valuesPath string) *Failure {
	switch extension := strings.ToLower(filepath.Ext(output)); {
	case extension == ".dfq" && valuesPath == "":
	case extension == ".dfd" && strings.ToLower(filepath.Ext(valuesPath)) == ".dfx":
		stem := func(path string) string { return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) }
		if stem(output) != stem(valuesPath) {
			return usageError("the .dfd and .dfx files must share one base name")
		}
	default:
		return usageError("write one .dfq file, or a .dfd file with --values naming its .dfx file")
	}
	return nil
}

// place publishes finished files, e.g. after 4D converted them to another
// character set, with the same guarantees as write.
func place(options map[string]string) (any, *Failure) {
	if options["source"] == "" || options["output"] == "" || (options["values"] == "") != (options["values-source"] == "") {
		return nil, usageError("--source and --output are required, --values-source goes with --values")
	}
	if err := checkNames(options["output"], options["values"]); err != nil {
		return nil, err
	}
	contents, total := [][]byte{}, 0
	for _, name := range []string{"source", "values-source"} {
		if options[name] == "" {
			continue
		}
		data, err := load(name, options[name], 4*defaultMaxInput)
		if err != nil {
			return nil, err
		}
		contents, total = append(contents, data), total+len(data)
	}
	if err := publish(options, contents); err != nil {
		return nil, err
	}
	return map[string]any{"protocol": 1, "bytes": total}, nil
}

// publish commits contents to --output and, when given, --values. Values go
// first: a watcher that sees the .dfd finds its .dfx in place.
func publish(options map[string]string, contents [][]byte) *Failure {
	paths, overwrite := []string{options["output"]}, options["overwrite"] != ""
	if options["values"] != "" {
		paths = []string{options["values"], options["output"]}
		contents = [][]byte{contents[1], contents[0]}
	}
	for _, path := range paths {
		if info, err := os.Lstat(path); err == nil && (!overwrite || !info.Mode().IsRegular()) {
			return fail(3, "output_exists", "%s already exists", path)
		}
	}
	for i, path := range paths {
		if err := commit(path, contents[i], overwrite); err != nil {
			if i > 0 && !overwrite {
				os.Remove(paths[0]) // created by this call
			}
			if errors.Is(err, os.ErrExist) {
				return fail(3, "output_exists", "%s already exists", path)
			}
			return fail(3, "io", "%v", err)
		}
	}
	return nil
}

// commit publishes a complete file under its final name, never a partial one.
func commit(path string, content []byte, overwrite bool) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), ".qdas-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	_, err = temporary.Write(content)
	if err == nil {
		err = temporary.Sync()
	}
	if closeError := temporary.Close(); err == nil {
		err = closeError
	}
	if err == nil {
		err = os.Chmod(temporary.Name(), 0o644)
	}
	if err != nil {
		return err
	}
	if !overwrite {
		if err = os.Link(temporary.Name(), path); err == nil || errors.Is(err, os.ErrExist) {
			return err
		}
		// The volume has no hard links; fall back to a checked rename.
		if _, err = os.Lstat(path); err == nil {
			return os.ErrExist
		}
	}
	return os.Rename(temporary.Name(), path)
}
