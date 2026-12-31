package main

import (
	"bytes"
	"encoding/binary"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Windows-1252 bytes 0x80-0x9F. Undefined bytes map to the same code point.
var cp1252 = [32]rune{
	0x20AC, 0x81, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, 0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0x8D, 0x017D, 0x8F,
	0x90, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, 0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0x9D, 0x017E, 0x0178,
}

func isASCII(data []byte) bool {
	for _, b := range data {
		if b >= 0x80 {
			return false
		}
	}
	return true
}

// decodeText follows the published rule: a BOM selects Unicode, no BOM means
// ANSI. An explicit encoding overrides the rule for files without a BOM.
func decodeText(data []byte, requested string) (text, used string, diagnostics []Diagnostic, err *Failure) {
	detected := ""
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		detected, data = "utf-8", data[3:]
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		detected, data = "utf-16le", data[2:]
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		detected, data = "utf-16be", data[2:]
	}
	used = requested
	if detected != "" {
		if requested != "auto" && requested != detected {
			return "", "", nil, fail(7, "encoding", "file has a %s byte order mark but %s was requested", detected, requested)
		}
		used = detected
	} else if requested == "auto" {
		used = "windows-1252"
		if !isASCII(data) && utf8.Valid(data) {
			diagnostics = append(diagnostics, Diagnostic{Code: "possible_utf8",
				Message: "no byte order mark, so the file was read as windows-1252, but its bytes are also valid UTF-8; pass encoding utf-8 if text looks wrong"})
		}
	}
	switch used {
	case "utf-8":
		if !utf8.Valid(data) {
			return "", "", nil, fail(7, "encoding", "file is not valid UTF-8")
		}
		text = string(data)
	case "windows-1252":
		var b strings.Builder
		for _, c := range data {
			if c >= 0x80 && c < 0xA0 {
				b.WriteRune(cp1252[c-0x80])
			} else {
				b.WriteRune(rune(c))
			}
		}
		text = b.String()
	default:
		var order binary.ByteOrder = binary.LittleEndian
		if used == "utf-16be" {
			order = binary.BigEndian
		}
		if len(data)%2 != 0 {
			return "", "", nil, fail(7, "encoding", "UTF-16 file has an odd number of bytes")
		}
		units := make([]uint16, len(data)/2)
		for i := range units {
			units[i] = order.Uint16(data[2*i:])
		}
		text = string(utf16.Decode(units))
	}
	return text, used, diagnostics, nil
}

// encodeText writes auto as plain ASCII when possible, otherwise UTF-8 + BOM.
func encodeText(text, requested string) ([]byte, string, *Failure) {
	if requested == "auto" {
		if isASCII([]byte(text)) {
			return []byte(text), "ascii", nil
		}
		requested = "utf-8"
	}
	switch requested {
	case "utf-8":
		return append([]byte{0xEF, 0xBB, 0xBF}, text...), requested, nil
	case "windows-1252":
		out := make([]byte, 0, len(text))
		line := 1
	next:
		for _, r := range text {
			if r == '\n' {
				line++
			}
			if r < 0x80 || r >= 0xA0 && r <= 0xFF {
				out = append(out, byte(r))
				continue
			}
			for i, mapped := range cp1252 {
				if r == mapped {
					out = append(out, byte(0x80+i))
					continue next
				}
			}
			failure := fail(7, "encoding", "character %q (U+%04X) does not exist in windows-1252; use encoding utf-8", r, r)
			failure.Line = line
			return nil, "", failure
		}
		return out, requested, nil
	default:
		var order binary.AppendByteOrder = binary.LittleEndian
		out := []byte{0xFF, 0xFE}
		if requested == "utf-16be" {
			order, out = binary.BigEndian, []byte{0xFE, 0xFF}
		}
		for _, unit := range utf16.Encode([]rune(text)) {
			out = order.AppendUint16(out, unit)
		}
		return out, requested, nil
	}
}
