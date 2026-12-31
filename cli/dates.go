package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// dateSeparators holds the notation the manual pairs with each order (3.1.3.2):
// DD.MM.YYYY, MM/DD/YYYY and YYYY-MM-DD.
var dateSeparators = map[string]string{"dmy": ".", "mdy": "/", "ymd": "-"}

var fileDate = regexp.MustCompile(`^(\d{1,4})([./-])(\d{1,2})([./-])(\d{1,4})(?:[/ ]+(\d{1,2}(?::\d{1,2}){0,2} ?(?:[aApP][mM]?)?))?$`)
var fileTime = regexp.MustCompile(`^(\d{1,2})(?::(\d{1,2}))?(?::(\d{1,2}))? ?([aApP])?[mM]?$`)
var isoDate = regexp.MustCompile(`^(\d{4})-(\d\d)-(\d\d)(?:T(\d\d):(\d\d)(?::(\d\d)(?:\.\d+)?)?)?$`)

const isoLayout = "2006-01-02T15:04:05"

type dateRule struct {
	order    string // auto, dmy, mdy or ymd
	fallback string // used only where the manual's notation does not decide; may be empty
}

// orderOf decides how one date is written. assumed marks use of the fallback.
func (r dateRule) orderOf(first, separator, last string) (order string, assumed bool) {
	switch {
	case len(first) == 4: // cannot be a day or a month
		return "ymd", false
	case r.order != "auto":
		return r.order, false
	case separator == ".":
		return "dmy", false
	case separator == "/":
		return "mdy", false
	case len(last) <= 2:
		return "ymd", false
	}
	return r.fallback, true // 03-04-2026 is not a notation the manual defines
}

func calendar(year, month, day, hour, minute, second int) (time.Time, bool) {
	t := time.Date(year, time.Month(month), day, hour, minute, second, 0, time.UTC)
	return t, t.Year() == year && int(t.Month()) == month && t.Day() == day &&
		t.Hour() == hour && t.Minute() == minute && t.Second() == second
}

// parse interprets K0004 text. clock is the time exactly as written.
func (r dateRule) parse(text string) (t time.Time, clock string, assumed, ok bool) {
	m := fileDate.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil || m[2] != m[4] {
		return
	}
	order, assumed := r.orderOf(m[1], m[2], m[5])
	var yearText, monthText, dayText string
	switch order {
	case "dmy":
		dayText, monthText, yearText = m[1], m[3], m[5]
	case "mdy":
		monthText, dayText, yearText = m[1], m[3], m[5]
	case "ymd":
		yearText, monthText, dayText = m[1], m[3], m[5]
	default:
		return time.Time{}, "", assumed, false
	}
	if len(yearText) == 3 || len(monthText) > 2 || len(dayText) > 2 {
		return time.Time{}, "", assumed, false
	}
	year, _ := strconv.Atoi(yearText)
	if len(yearText) <= 2 { // the manual has no century rule; this is POSIX's
		if year += 1900; year < 1969 {
			year += 100
		}
	}
	month, _ := strconv.Atoi(monthText)
	day, _ := strconv.Atoi(dayText)
	hour, minute, second := 0, 0, 0
	if clock = m[6]; clock != "" {
		c := fileTime.FindStringSubmatch(clock)
		if c == nil {
			return time.Time{}, "", assumed, false
		}
		hour, _ = strconv.Atoi(c[1])
		minute, _ = strconv.Atoi(c[2])
		second, _ = strconv.Atoi(c[3])
		if c[4] != "" {
			if hour < 1 || hour > 12 {
				return time.Time{}, "", assumed, false
			}
			hour %= 12
			if strings.EqualFold(c[4], "p") {
				hour += 12
			}
		}
	}
	t, ok = calendar(year, month, day, hour, minute, second)
	return t, clock, assumed, ok
}

func parseISO(text string) (time.Time, bool) {
	m := isoDate.FindStringSubmatch(text)
	if m == nil {
		return time.Time{}, false
	}
	var n [6]int
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	return calendar(n[0], n[1], n[2], n[3], n[4], n[5])
}

func formatDate(t time.Time, order string) string {
	s := dateSeparators[order]
	switch order {
	case "mdy":
		return fmt.Sprintf("%02d%s%02d%s%04d", t.Month(), s, t.Day(), s, t.Year())
	case "ymd":
		return fmt.Sprintf("%04d%s%02d%s%02d", t.Year(), s, t.Month(), s, t.Day())
	}
	return fmt.Sprintf("%02d%s%02d%s%04d", t.Day(), s, t.Month(), s, t.Year())
}

// writeDate chooses the K0004 text for one measurement. K0004 is kept verbatim
// unless an order was requested; dateTime alone is formatted.
func (r dateRule) writeDate(path string, m Measurement) (string, *Failure) {
	raw, isText := m["K0004"].(string)
	if m["K0004"] != nil && !isText {
		return "", invalid(path+".K0004", "expected Text")
	}
	iso, isText := m["dateTime"].(string)
	if m["dateTime"] != nil && !isText {
		return "", invalid(path+".dateTime", "expected Text")
	}
	if raw == "" && iso == "" {
		return "", nil
	}
	if err := checkText(path+".K0004", raw); err != nil {
		return "", err
	}
	var moment time.Time
	if iso != "" {
		var ok bool
		if moment, ok = parseISO(iso); !ok {
			return "", invalid(path+".dateTime", "expected YYYY-MM-DD or YYYY-MM-DDThh:mm:ss without a time zone")
		}
	}
	if iso != "" && raw != "" {
		agrees := false
		for order := range dateSeparators {
			if t, _, _, ok := (dateRule{order: order}).parse(raw); ok && t.Equal(moment) {
				agrees = true
			}
		}
		if !agrees {
			return "", invalid(path+".dateTime", "dateTime and K0004 disagree; remove the one that is out of date")
		}
	}
	if raw != "" && r.order == "auto" {
		return raw, nil
	}
	clock := moment.Format("15:04:05")
	if raw != "" {
		t, written, _, ok := (dateRule{order: "auto", fallback: r.fallback}).parse(raw)
		if iso == "" {
			if !ok {
				return "", invalid(path+".K0004", "date order cannot be determined; give dateTime instead")
			}
			moment = t
		}
		if ok {
			clock = written
		}
	}
	order := r.order
	if order == "auto" {
		order = r.fallback
	}
	text := formatDate(moment, order)
	if clock != "" {
		text += "/" + clock
	}
	return text, nil
}
