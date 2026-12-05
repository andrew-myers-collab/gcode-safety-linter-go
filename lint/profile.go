package lint

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Units are the length units of a profile or a program.
type Units int

const (
	MM Units = iota
	Inch
)

func (u Units) String() string {
	if u == Inch {
		return "inch"
	}
	return "mm"
}

// Profile holds the machine limits. Lengths and feeds are in Units.
type Profile struct {
	Name       string
	Units      Units
	Min, Max   [3]float64 // X, Y, Z travel in program coordinates
	SafeZ      float64
	MaxFeed    float64
	MinSpindle float64
	MaxSpindle float64
	ToolMin    float64
	ToolMax    float64
}

// numberKeys are the keys with a number value, in this order.
var numberKeys = []string{
	"x_min", "x_max", "y_min", "y_max", "z_min", "z_max",
	"safe_z", "max_feed", "min_spindle", "max_spindle",
}

// Describe gives one "key = value" line per key, sorted by key.
func (p Profile) Describe() []string {
	lines := []string{
		"max_feed = " + num(p.MaxFeed),
		"max_spindle = " + num(p.MaxSpindle),
		"min_spindle = " + num(p.MinSpindle),
		"name = " + p.Name,
		"safe_z = " + num(p.SafeZ),
		"tools = " + num(p.ToolMin) + "-" + num(p.ToolMax),
		"units = " + p.Units.String(),
		"x_max = " + num(p.Max[0]),
		"x_min = " + num(p.Min[0]),
		"y_max = " + num(p.Max[1]),
		"y_min = " + num(p.Min[1]),
		"z_max = " + num(p.Max[2]),
		"z_min = " + num(p.Min[2]),
	}
	sort.Strings(lines)
	return lines
}

// parseProfileNumber reads a finite decimal number. Hex forms are refused.
func parseProfileNumber(s string) (float64, bool) {
	if strings.ContainsAny(s, "xX_") {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, false
	}
	return v, true
}

// ParseProfile reads profile text. The error holds one GC100 line per problem.
func ParseProfile(text string) (Profile, error) {
	var errs []string
	lineErr := func(n int, msg string) {
		errs = append(errs, fmt.Sprintf("GC100 error    line %d  %s", n, msg))
	}
	seen := map[string]bool{}
	values := map[string]float64{}
	p := Profile{Name: "unnamed"}
	unitsOK, toolsOK := false, false

	for idx, raw := range SplitLines(text) {
		n := idx + 1
		line, _, _ := strings.Cut(raw, "#")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			lineErr(n, "expected 'key = value'")
			continue
		}
		key, val := strings.TrimSpace(k), strings.TrimSpace(v)
		if seen[key] {
			lineErr(n, fmt.Sprintf("duplicate key '%s'", key))
			continue
		}
		seen[key] = true
		switch key {
		case "name":
			p.Name = val
		case "units":
			switch val {
			case "mm":
				p.Units, unitsOK = MM, true
			case "inch":
				p.Units, unitsOK = Inch, true
			default:
				lineErr(n, fmt.Sprintf("units must be mm or inch, not '%s'", val))
			}
		case "tools":
			lo, hi, err := parseTools(val)
			if err != nil {
				lineErr(n, err.Error())
			} else {
				p.ToolMin, p.ToolMax, toolsOK = lo, hi, true
			}
		default:
			if !slices.Contains(numberKeys, key) {
				lineErr(n, fmt.Sprintf("unknown key '%s'", key))
			} else if x, ok := parseProfileNumber(val); ok {
				values[key] = x
			} else {
				lineErr(n, fmt.Sprintf("bad number '%s' for %s", val, key))
			}
		}
	}

	for _, k := range append(append([]string{}, numberKeys...), "units", "tools") {
		if !seen[k] {
			errs = append(errs, fmt.Sprintf("GC100 error    missing key '%s'", k))
		}
	}
	if !unitsOK || !toolsOK || len(values) < len(numberKeys) {
		return p, errors.New(strings.Join(errs, "\n"))
	}
	p.Min = [3]float64{values["x_min"], values["y_min"], values["z_min"]}
	p.Max = [3]float64{values["x_max"], values["y_max"], values["z_max"]}
	p.SafeZ = values["safe_z"]
	p.MaxFeed = values["max_feed"]
	p.MinSpindle = values["min_spindle"]
	p.MaxSpindle = values["max_spindle"]

	for a, axis := range []string{"x", "y", "z"} {
		if lo, hi := p.Min[a], p.Max[a]; lo >= hi {
			errs = append(errs, fmt.Sprintf("GC100 error    %s_min >= %s_max (%s >= %s)", axis, axis, num(lo), num(hi)))
		}
	}
	if p.MinSpindle >= p.MaxSpindle {
		errs = append(errs, fmt.Sprintf("GC100 error    min_spindle >= max_spindle (%s >= %s)", num(p.MinSpindle), num(p.MaxSpindle)))
	}
	if p.MaxFeed <= 0 {
		errs = append(errs, fmt.Sprintf("GC100 error    max_feed must be above 0 (got %s)", num(p.MaxFeed)))
	}
	if len(errs) > 0 {
		return p, errors.New(strings.Join(errs, "\n"))
	}
	return p, nil
}

// parseTools reads a tool range such as "1-20".
func parseTools(val string) (float64, float64, error) {
	bad := fmt.Errorf("tools must be 'first-last' with whole numbers, not '%s'", val)
	a, b, ok := strings.Cut(val, "-")
	if !ok {
		return 0, 0, bad
	}
	lo, okLo := parseU32(strings.TrimSpace(a))
	hi, okHi := parseU32(strings.TrimSpace(b))
	if !okLo || !okHi {
		return 0, 0, bad
	}
	if lo > hi {
		return 0, 0, fmt.Errorf("tools first number is above the last (%d > %d)", lo, hi)
	}
	return float64(lo), float64(hi), nil
}

// parseU32 reads a whole number 0 to 2^32-1. One leading '+' is allowed.
func parseU32(s string) (uint64, bool) {
	v, err := strconv.ParseUint(strings.TrimPrefix(s, "+"), 10, 32)
	return v, err == nil
}
