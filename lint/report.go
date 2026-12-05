package lint

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Severity of a finding. The order is used by --min-severity.
type Severity int

const (
	Info Severity = iota
	Warning
	Error
)

func (s Severity) String() string {
	switch s {
	case Info:
		return "info"
	case Warning:
		return "warning"
	}
	return "error"
}

// ParseSeverity reads "info", "warning", or "error".
func ParseSeverity(s string) (Severity, bool) {
	for _, v := range []Severity{Info, Warning, Error} {
		if v.String() == s {
			return v, true
		}
	}
	return Info, false
}

// Rule is one row of the rule table.
type Rule struct {
	ID       string
	Severity Severity
	Text     string
}

// Rules is the rule table, in ID order.
var Rules = []Rule{
	{"GC001", Error, "bad syntax: unknown text, unclosed comment, or line over 256 characters"},
	{"GC002", Error, "G or M code not in the supported list"},
	{"GC003", Error, "duplicate word, or two codes of one modal group on a line"},
	{"GC010", Error, "F above max_feed (after unit conversion)"},
	{"GC011", Error, "G1, G2, or G3 move with F unset or F = 0"},
	{"GC012", Error, "S above max_spindle"},
	{"GC013", Warning, "spindle on (M3 or M4) with S below min_spindle or unset"},
	{"GC014", Error, "G1, G2, or G3 move with the spindle off"},
	{"GC020", Error, "G0 move that changes X or Y while the start or end Z is below safe_z"},
	{"GC021", Warning, "G0 move whose end Z is below safe_z (rapid plunge)"},
	{"GC030", Error, "end point or arc extreme outside the machine envelope"},
	{"GC031", Warning, "incremental move before any absolute move on that axis"},
	{"GC040", Warning, "no M2 or M30 at the end of the program"},
	{"GC041", Warning, "cutter compensation (G41 or G42) still active at M6 or at program end"},
	{"GC042", Warning, "canned cycle still active (no G80) at M6, at program end, or before G0 or G1"},
	{"GC043", Warning, "M6 with the spindle on (no M5 before it)"},
	{"GC044", Error, "M6 with no T word since the last M6"},
	{"GC045", Error, "T outside the profile tool range"},
	{"GC046", Warning, "G41 or G42 with no D word on that line or before"},
	{"GC047", Warning, "first G1, G2, or G3 move after M6 with no G43 H since that M6"},
	{"GC050", Warning, "no G20 or G21 before the first motion (profile units assumed)"},
	{"GC051", Warning, "no G90 or G91 before the first motion (G90 assumed)"},
	{"GC060", Error, "G2 or G3 with neither I/J nor R, or with R = 0"},
	{"GC061", Error, "I/J arc start and end radius differ by more than 0.01 mm (0.0005 inch)"},
	{"GC062", Error, "R arc whose chord is longer than 2|R|"},
	{"GC090", Info, "unsupported feature; envelope checks may be wrong from that line on"},
	{"GC100", Error, "bad machine profile: missing key, bad number, min >= max, or unknown key"},
}

// SeverityOf gives the severity of a rule ID. An unknown ID counts as an error.
func SeverityOf(id string) Severity {
	for _, r := range Rules {
		if r.ID == id {
			return r.Severity
		}
	}
	return Error
}

// Finding is one rule hit on one program line.
type Finding struct {
	ID       string
	Severity Severity
	Line     int
	Message  string
}

// RuleTable gives one text line per rule.
func RuleTable() []string {
	out := make([]string, len(Rules))
	for i, r := range Rules {
		out[i] = fmt.Sprintf("%s  %-8s %s", r.ID, r.Severity, r.Text)
	}
	return out
}

// TextLine gives the text form: "GC020 error    line 14  message".
func TextLine(f Finding) string {
	return fmt.Sprintf("%s %-8s line %d  %s", f.ID, f.Severity, f.Line, f.Message)
}

// Counts gives the number of errors, warnings, and infos.
func Counts(fs []Finding) (errs, warns, infos int) {
	for _, f := range fs {
		switch f.Severity {
		case Error:
			errs++
		case Warning:
			warns++
		default:
			infos++
		}
	}
	return
}

// Summary gives the last line of the text report.
func Summary(fs []Finding) string {
	e, w, i := Counts(fs)
	return fmt.Sprintf("%d finding(s): %d error(s), %d warning(s), %d info", len(fs), e, w, i)
}

// TextReport gives one finding per line, then the summary line.
func TextReport(fs []Finding) string {
	var b strings.Builder
	for _, f := range fs {
		b.WriteString(TextLine(f) + "\n")
	}
	b.WriteString(Summary(fs) + "\n")
	return b.String()
}

// JSONEscape escapes a string for a JSON string value.
// Only '"', '\', and control characters change; other text stays as it is.
func JSONEscape(s string) string {
	var b strings.Builder
	for _, c := range s {
		switch {
		case c == '"':
			b.WriteString(`\"`)
		case c == '\\':
			b.WriteString(`\\`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\t':
			b.WriteString(`\t`)
		case c < 0x20:
			fmt.Fprintf(&b, `\u%04x`, c)
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// JSONReport writes the report by hand, so that the key order and the
// layout are the same as in the original.
func JSONReport(file, profile string, fs []Finding) string {
	var b strings.Builder
	fmt.Fprintf(&b, `{"file":"%s","profile":"%s","findings":[`, JSONEscape(file), JSONEscape(profile))
	for k, f := range fs {
		if k > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "\n  {\"id\":\"%s\",\"severity\":\"%s\",\"line\":%d,\"message\":\"%s\"}",
			f.ID, f.Severity, f.Line, JSONEscape(f.Message))
	}
	if len(fs) > 0 {
		b.WriteByte('\n')
	}
	e, w, i := Counts(fs)
	fmt.Fprintf(&b, `],"counts":{"error":%d,"warning":%d,"info":%d}}`, e, w, i)
	return b.String()
}

// num formats a float in its shortest form with no exponent (12000, 2.5).
func num(v float64) string {
	if s, ok := special(v); ok {
		return s
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// fix3 formats a float with 3 decimals (2.000).
func fix3(v float64) string {
	if s, ok := special(v); ok {
		return s
	}
	return strconv.FormatFloat(v, 'f', 3, 64)
}

// special spells infinity and NaN the same way as the original.
func special(v float64) (string, bool) {
	switch {
	case math.IsInf(v, 1):
		return "inf", true
	case math.IsInf(v, -1):
		return "-inf", true
	case math.IsNaN(v):
		return "NaN", true
	}
	return "", false
}
