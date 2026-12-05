package lint

import (
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

// head is a valid program start: units, tool 1 with G43 H1, spindle on.
const head = "G21 G90 G17\nT1 M6\nG43 H1 G0 Z25.\nS8000 M3\n"

func sampleProfileText(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../samples/demo_mill.profile")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func sampleProfile(t *testing.T) Profile {
	t.Helper()
	p, err := ParseProfile(sampleProfileText(t))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func ids(fs []Finding) []string {
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = f.ID
	}
	return out
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// ---- lexer ----

func TestLexWords(t *testing.T) {
	tests := []struct {
		line    string
		letters string
		values  []float64
	}{
		{"G1 X-1.5 Y2 F100", "GXYF", []float64{1, -1.5, 2, 100}},
		{"G0 (move to start) X1 ; rest of line Y9", "GX", []float64{0, 1}},
		{"/G0 X1", "GX", []float64{0, 1}},
		{"N10 G1 X1", "GX", []float64{1, 1}},
		{"g1 x2.5 f300", "GXF", []float64{1, 2.5, 300}},
		{"G01 X.5 Y-.25", "GXY", []float64{1, 0.5, -0.25}},
		{"G 1 X 1 0", "GX", []float64{1, 10}},
		{"%", "", nil},
		{"", "", nil},
	}
	for _, tc := range tests {
		t.Run(tc.line, func(t *testing.T) {
			l := LexLine(tc.line)
			if len(l.Errors) > 0 {
				t.Fatalf("errors: %v", l.Errors)
			}
			var got strings.Builder
			for i, w := range l.Words {
				got.WriteRune(w.Letter)
				if w.Value != tc.values[i] {
					t.Errorf("word %d value %v, want %v", i, w.Value, tc.values[i])
				}
			}
			if got.String() != tc.letters {
				t.Errorf("letters %q, want %q", got.String(), tc.letters)
			}
		})
	}
	if w := LexLine("G01 X1").Words[0]; w.Text != "G01" {
		t.Errorf("text %q, want G01", w.Text)
	}
}

func TestLexErrors(t *testing.T) {
	tests := []struct {
		line, id, msg string
	}{
		{"G0 (no end X1", "GC001", "comment is not closed"},
		{"G0 X1 @", "GC001", "text '@' is not a word"},
		{"G0 X", "GC001", "bad number '' after X"},
		{"G0 X1.2.3", "GC001", "bad number '1.2.3' after X"},
		{"A10", "GC001", "address letter A is not supported"},
		{"G0 X1 (" + strings.Repeat("C", 300) + ")", "GC001", "line is longer than 256 characters"},
		{"X1 X2", "GC003", "two X words on one line"},
		{"G0 G1 X1", "GC003", "G0 and G1 are in the same modal group"},
		{"M3 M5", "GC003", "M3 and M5 are in the same modal group"},
	}
	for _, tc := range tests {
		t.Run(tc.line, func(t *testing.T) {
			l := LexLine(tc.line)
			if len(l.Errors) != 1 || l.Errors[0] != (Problem{tc.id, tc.msg}) {
				t.Errorf("got %v, want %s %q", l.Errors, tc.id, tc.msg)
			}
		})
	}
	// Different modal groups on one line are allowed.
	if l := LexLine("G0 G90 G21 M3 M8"); len(l.Errors) > 0 {
		t.Errorf("unexpected errors %v", l.Errors)
	}
}

func TestLexUnsupported(t *testing.T) {
	for line, kind := range map[string]string{
		"#100 = 5":     "macro variable (#)",
		"O100 (DEMO)":  "O-word program number or O-call",
		"N5 O200":      "O-word program number or O-call",
		"G0 X#1 (var)": "macro variable (#)",
	} {
		l := LexLine(line)
		if len(l.Errors) > 0 || len(l.Unsupported) != 1 || l.Unsupported[0] != kind {
			t.Errorf("%q: errors %v, unsupported %v", line, l.Errors, l.Unsupported)
		}
	}
}

func TestModalGroup(t *testing.T) {
	tests := []struct {
		letter rune
		v      float64
		group  int
		ok     bool
	}{
		{'G', 0, 1, true}, {'G', 83, 1, true}, {'G', 4, 0, true}, {'G', 18, 2, true},
		{'G', 91, 3, true}, {'G', 94, 5, true}, {'G', 20, 6, true}, {'G', 42, 7, true},
		{'G', 49, 8, true}, {'G', 59, 12, true}, {'G', 28, 0, false}, {'G', 43.1, 0, false},
		{'M', 30, 104, true}, {'M', 6, 106, true}, {'M', 4, 107, true}, {'M', 8, 108, true},
		{'M', 99, 110, true}, {'M', 50, 0, false}, {'M', 1000, 0, false},
	}
	for _, tc := range tests {
		g, ok := ModalGroup(tc.letter, tc.v)
		if g != tc.group || ok != tc.ok {
			t.Errorf("%c%v: got (%d, %v), want (%d, %v)", tc.letter, tc.v, g, ok, tc.group, tc.ok)
		}
	}
}

func TestSplitLines(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"a", []string{"a"}},
		{"a\n", []string{"a"}},
		{"a\r\nb\r\n", []string{"a", "b"}},
		{"a\n\nb", []string{"a", "", "b"}},
	}
	for _, tc := range tests {
		if got := SplitLines(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("%q: got %q, want %q", tc.in, got, tc.want)
		}
	}
}

// ---- profile ----

func TestProfileSample(t *testing.T) {
	p := sampleProfile(t)
	if p.Name != "DEMO-MILL-3AX" || p.Units != MM || p.Max != [3]float64{500, 300, 100} ||
		p.Min != [3]float64{0, 0, -150} || p.SafeZ != 5 || p.MaxFeed != 5000 ||
		p.MaxSpindle != 12000 || p.ToolMin != 1 || p.ToolMax != 20 {
		t.Errorf("profile %+v", p)
	}
	if d := p.Describe(); d[0] != "max_feed = 5000" || !slices.Contains(d, "tools = 1-20") {
		t.Errorf("describe %q", d)
	}
}

func TestProfileErrors(t *testing.T) {
	sample := sampleProfileText(t)
	tests := []struct {
		name, text, want string
	}{
		{"units", strings.Replace(sample, "units = mm", "units = cm", 1), "units must be mm or inch, not 'cm'"},
		{"unknown key", sample + "\nspindle_max = 9000\n", "unknown key 'spindle_max'"},
		{"min not below max", strings.Replace(sample, "x_min = 0.0", "x_min = 600.0", 1), "GC100 error    x_min >= x_max (600 >= 500)"},
		{"missing key", strings.Replace(sample, "safe_z = 5.0", "", 1), "GC100 error    missing key 'safe_z'"},
		{"bad number", strings.Replace(sample, "max_feed = 5000", "max_feed = fast", 1), "bad number 'fast' for max_feed"},
		{"hex number", strings.Replace(sample, "max_feed = 5000", "max_feed = 0x10", 1), "bad number '0x10' for max_feed"},
		{"infinite number", strings.Replace(sample, "max_feed = 5000", "max_feed = inf", 1), "bad number 'inf' for max_feed"},
		{"duplicate key", sample + "safe_z = 6\n", "duplicate key 'safe_z'"},
		{"no equals", sample + "just text\n", "expected 'key = value'"},
		{"spindle range", strings.Replace(sample, "min_spindle = 100", "min_spindle = 20000", 1), "min_spindle >= max_spindle (20000 >= 12000)"},
		{"zero feed", strings.Replace(sample, "max_feed = 5000", "max_feed = 0", 1), "max_feed must be above 0 (got 0)"},
		{"tools reversed", strings.Replace(sample, "tools = 1-20", "tools = 20-1", 1), "tools first number is above the last (20 > 1)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseProfile(tc.text)
			if err == nil || !strings.HasPrefix(err.Error(), "GC100") || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v, want %q", err, tc.want)
			}
		})
	}
	// Inch is a valid unit.
	p, err := ParseProfile(strings.Replace(sample, "units = mm", "units = inch", 1))
	if err != nil || p.Units != Inch {
		t.Errorf("inch profile: %v %v", p.Units, err)
	}
}

func TestParseTools(t *testing.T) {
	tests := []struct {
		in     string
		lo, hi float64
		ok     bool
	}{
		{"1-20", 1, 20, true}, {"5-5", 5, 5, true}, {" 2 - 8 ", 2, 8, true}, {"+1-3", 1, 3, true},
		{"20-1", 0, 0, false}, {"1 to 20", 0, 0, false}, {"1.5-3", 0, 0, false}, {"-1-3", 0, 0, false},
	}
	for _, tc := range tests {
		lo, hi, err := parseTools(strings.TrimSpace(tc.in))
		if (err == nil) != tc.ok || lo != tc.lo || hi != tc.hi {
			t.Errorf("%q: got %v %v %v", tc.in, lo, hi, err)
		}
	}
}

// ---- arcs ----

func TestCenterFromR(t *testing.T) {
	tests := []struct {
		name       string
		start, end Point
		r          float64
		cw         bool
		want       Point
		err        string
	}{
		{"short CCW", Point{0, 0}, Point{10, 10}, 10, false, Point{0, 10}, ""},
		{"long CCW", Point{0, 0}, Point{10, 10}, -10, false, Point{10, 0}, ""},
		{"short CW", Point{0, 0}, Point{10, 10}, 10, true, Point{10, 0}, ""},
		{"half circle", Point{0, 0}, Point{20, 0}, 10, true, Point{10, 0}, ""},
		{"chord too long", Point{0, 0}, Point{20, 0}, 5, true, Point{}, "R arc chord 20.000 is longer than 2|R| = 10.000"},
		{"same point", Point{3, 3}, Point{3, 3}, 5, true, Point{}, "R arc with the same start and end point (use I/J for a full circle)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := CenterFromR(tc.start, tc.end, tc.r, tc.cw, 0.01)
			if tc.err != "" {
				if err == nil || err.Error() != tc.err {
					t.Errorf("error %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil || Dist(c, tc.want) > 1e-6 {
				t.Errorf("center %v (%v), want %v", c, err, tc.want)
			}
		})
	}
}

func TestExtremes(t *testing.T) {
	has := func(pts []Point, p Point) bool {
		return slices.ContainsFunc(pts, func(q Point) bool { return Dist(p, q) < 1e-6 })
	}
	tests := []struct {
		name            string
		start, end, ctr Point
		cw              bool
		n               int
		in, out         []Point
	}{
		{"CCW quarter", Point{10, 0}, Point{0, 10}, Point{0, 0}, false, 2, []Point{{0, 10}, {10, 0}}, []Point{{-10, 0}}},
		{"full circle", Point{10, 0}, Point{10, 0}, Point{0, 0}, true, 4, []Point{{-10, 0}, {0, -10}}, nil},
		{"CCW half over the top", Point{10, 0}, Point{-10, 0}, Point{0, 0}, false, 3, []Point{{0, 10}}, []Point{{0, -10}}},
		{"CW half under the bottom", Point{10, 0}, Point{-10, 0}, Point{0, 0}, true, 3, []Point{{0, -10}}, []Point{{0, 10}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pts := Extremes(tc.start, tc.end, tc.ctr, tc.cw)
			if len(pts) != tc.n {
				t.Errorf("%d points, want %d: %v", len(pts), tc.n, pts)
			}
			for _, p := range tc.in {
				if !has(pts, p) {
					t.Errorf("missing %v in %v", p, pts)
				}
			}
			for _, p := range tc.out {
				if has(pts, p) {
					t.Errorf("unexpected %v in %v", p, pts)
				}
			}
		})
	}
}

// ---- rules ----

// ruleCases has one or more programs per rule ID. fires tells if the rule must fire.
var ruleCases = []struct {
	id    string
	prog  string
	fires bool
}{
	{"GC001", "G21 G90\nG0 X1 @\nM30\n", true},
	{"GC001", head + "M30\n", false},
	{"GC002", head + "G43.1\nM30\n", true},
	{"GC002", head + "M99\nM30\n", true},
	{"GC002", head + "G28\nM30\n", true},
	{"GC002", head + "G94 M8\nM9\nM30\n", false},
	{"GC003", head + "G0 G1 X1\nM30\n", true},
	{"GC010", head + "G1 Z-1. F6000.\nM30\n", true},
	{"GC010", head + "G1 Z-1. F5000.\nM30\n", false},
	{"GC010", "G20 G90\nG0 X1. Y1. Z1.\nF250.\nM30\n", true}, // 250 in/min = 6350 mm/min
	{"GC011", head + "G1 Z-1.\nM30\n", true},
	{"GC011", head + "G1 Z-1. F0\nM30\n", true},
	{"GC011", head + "G1 Z-1. F100.\nM30\n", false},
	{"GC012", head + "S20000\nM30\n", true},
	{"GC012", head + "S12000\nM30\n", false},
	{"GC013", "G21 G90\nM3\nM30\n", true},
	{"GC013", "G21 G90\nS50 M3\nM30\n", true},
	{"GC013", "G21 G90\nS500 M3\nM30\n", false},
	{"GC014", head + "M5\nG1 Z-1. F100.\nM30\n", true},
	{"GC014", head + "G1 Z-1. F100.\nM30\n", false},
	{"GC020", head + "G0 X10. Y10.\nG1 Z2. F100.\nG0 X20.\nM30\n", true},
	{"GC020", head + "G0 X10. Y10.\nG0 Z-1.\nM30\n", false},
	{"GC020", head + "G0 X10. Y10.\nG81 X20. Y20. Z-5. R3. F100.\nX30.\nG80\nM30\n", true},
	{"GC021", head + "G0 X10. Y10.\nG0 Z-3.\nM30\n", true},
	{"GC021", head + "G0 X10. Y10.\nG0 Z5.\nM30\n", false},
	{"GC030", head + "G0 X600. Y10.\nM30\n", true},
	{"GC030", head + "G0 X500. Y300.\nG1 Z-150. F100.\nG0 Z25.\nG0 X0. Y0.\nM30\n", false},
	{"GC030", head + "G0 X200. Y290.\nG1 Z-1. F100.\nG3 X160. Y290. I-20. J0.\nM30\n", true},
	{"GC030", head + "G0 X200. Y250.\nG1 Z-1. F100.\nG3 X160. Y250. I-20. J0.\nG2 X120. Y250. I-20. J0.\nM30\n", false},
	{"GC031", head + "G91\nG0 X10.\nM30\n", true},
	{"GC031", "G21 G90\nG0 X5.\nG91\nG0 X5.\nM30\n", false},
	{"GC040", head, true},
	{"GC040", head + "M30\n", false},
	{"GC041", head + "G41 D1\nM5\nT2 M6\nM30\n", true},
	{"GC041", head + "G41 D1\nG40\nM5\nT2 M6\nM30\n", false},
	{"GC042", head + "G81 X10. Y10. Z-5. R5. F100.\nG0 Z25.\nM30\n", true},
	{"GC042", head + "G81 X10. Y10. Z-5. R5. F100.\nM30\n", true},
	{"GC042", head + "G81 X10. Y10. Z-5. R5. F100.\nG80\nG0 Z25.\nM30\n", false},
	{"GC043", head + "T2 M6\nM30\n", true},
	{"GC043", head + "M5\nT2 M6\nM30\n", false},
	{"GC044", head + "M5\nM6\nM30\n", true},
	{"GC044", head + "M5\nT2\nM6\nM30\n", false},
	{"GC045", head + "T25\nM30\n", true},
	{"GC045", head + "T2.5\nM30\n", true},
	{"GC045", head + "T20\nM30\n", false},
	{"GC046", head + "G41\nG40\nM30\n", true},
	{"GC046", head + "G41 D1\nG40\nM30\n", false},
	{"GC047", "G21 G90\nT1 M6\nS1000 M3\nG0 X10. Y10. Z5.\nG1 Z-1. F100.\nM30\n", true},
	{"GC047", head + "G0 X10. Y10.\nG1 Z-1. F100.\nM30\n", false},
	{"GC050", "G90\nG0 X10. Y10. Z25.\nM30\n", true},
	{"GC050", "G21\nG0 X10. Y10. Z25.\nM30\n", false},
	{"GC051", "G21\nG0 X10. Y10. Z25.\nM30\n", true},
	{"GC051", "G90\nG0 X10. Y10. Z25.\nM30\n", false},
	{"GC060", head + "G0 X100. Y100.\nG1 Z-1. F500.\nG2 X120. Y100.\nM30\n", true},
	{"GC060", head + "G0 X100. Y100.\nG1 Z-1. F500.\nG2 X120. Y100. R0\nM30\n", true},
	{"GC061", head + "G0 X100. Y100.\nG1 Z-1. F500.\nG2 X120. Y100. I5. J0.\nM30\n", true},
	{"GC061", head + "G0 X100. Y100.\nG1 Z-1. F500.\nG2 X120. Y100. I10. J0.\nM30\n", false},
	{"GC062", head + "G0 X100. Y100.\nG1 Z-1. F500.\nG2 X120. Y100. R5.\nM30\n", true},
	{"GC062", head + "G0 X100. Y100.\nG1 Z-1. F500.\nG2 X120. Y100. R10.\nM30\n", false},
	{"GC090", head + "G18\nM30\n", true},
	{"GC090", head + "G55\nM30\n", true},
	{"GC090", head + "M98 P100\nM30\n", true},
	{"GC090", head + "G54\nM30\n", false},
}

func TestRules(t *testing.T) {
	p := sampleProfile(t)
	for _, tc := range ruleCases {
		name := tc.id + "/quiet"
		if tc.fires {
			name = tc.id + "/fires"
		}
		t.Run(name, func(t *testing.T) {
			got := ids(Check(tc.prog, p))
			if slices.Contains(got, tc.id) != tc.fires {
				t.Errorf("findings %v; want %s fires=%v\nprogram:\n%s", got, tc.id, tc.fires, tc.prog)
			}
		})
	}
}

func TestRuleMessages(t *testing.T) {
	p := sampleProfile(t)
	tests := []struct {
		prog, id string
		line     int
		msg      string
	}{
		{head + "G0 X10. Y10.\nG1 Z2. F100.\nG0 X20.\nM30\n", "GC020", 7, "rapid move in XY below safe Z (Z=2.000 < 5.000)"},
		{head + "G0 X600. Y10.\nM30\n", "GC030", 5, "X=600.000 is outside the envelope 0.000 to 500.000"},
		{head + "G0 X600. Y-5.\nM30\n", "GC030", 5, "X=600.000 is outside the envelope 0.000 to 500.000; Y=-5.000 is outside the envelope 0.000 to 300.000"},
		{"G21 G90\nS50 M3\nM30\n", "GC013", 2, "spindle on with S50 below min_spindle 100"},
		{"G21 G90\nM3\nM30\n", "GC013", 2, "spindle on with no S word"},
		{"G21 G90\nT1 M6\nS1000 M3\nG0 X10. Y10. Z5.\nG1 Z-1. F100.\nM30\n", "GC047", 5, "first cutting move after M6 (T1) with no G43 H since that M6"},
		{"G90\nG0 X10. Y10. Z25.\nM30\n", "GC050", 2, "no G20 or G21 before the first motion (mm assumed)"},
		{head + "G91\nG0 X10.\nM30\n", "GC031", 6, "incremental X move before any absolute X position"},
		{head + "G81 X10. Y10. Z-5. R5. F100.\nM30\n", "GC042", 6, "canned cycle still active at program end (no G80)"},
		{head + "G28\nM30\n", "GC002", 5, "G28 is not in the supported code list"},
		{head + "G18\nM30\n", "GC090", 5, "G18/G19 plane selection is not supported; envelope checks may be wrong from this line on"},
	}
	for _, tc := range tests {
		t.Run(tc.id, func(t *testing.T) {
			for _, f := range Check(tc.prog, p) {
				if f.ID == tc.id {
					if f.Line != tc.line || f.Message != tc.msg {
						t.Errorf("got line %d %q, want line %d %q", f.Line, f.Message, tc.line, tc.msg)
					}
					return
				}
			}
			t.Errorf("%s did not fire", tc.id)
		})
	}
}

func TestGC090OncePerKind(t *testing.T) {
	fs := Check(head+"G18\nG18\nM98 P100\nM30\n", sampleProfile(t))
	var hits []Finding
	for _, f := range fs {
		if f.ID == "GC090" {
			hits = append(hits, f)
		}
	}
	if len(hits) != 2 || hits[0].Severity != Info || !strings.Contains(hits[0].Message, "envelope checks may be wrong") {
		t.Errorf("GC090 hits %v", hits)
	}
}

func TestLinesAfterProgramEnd(t *testing.T) {
	if fs := Check("G21 G90\nM30\nG0 X999.\n", sampleProfile(t)); len(fs) != 0 {
		t.Errorf("findings after M30: %v", fs)
	}
}

func TestFindingsSortedByLine(t *testing.T) {
	// GC040 is added after the loop, at the last line; GC041 follows it.
	fs := Check(head+"G41 D1\n", sampleProfile(t))
	got := ids(fs)
	if !slices.Equal(got, []string{"GC040", "GC041"}) || fs[0].Line != 5 || fs[1].Line != 5 {
		t.Errorf("findings %v", fs)
	}
}

// ---- modal state ----

func TestState(t *testing.T) {
	p := sampleProfile(t)
	state := func(prog string) State { _, st := Run(prog, p); return st }

	st := state("G21 G90\nG0 X10. Y20. Z30.\nG91\nG0 X5. Z-10.\n")
	if !near(st.Pos[0], 15) || !near(st.Pos[1], 20) || !near(st.Pos[2], 20) || !st.Incremental {
		t.Errorf("incremental: %+v", st)
	}
	st = state("G20 G90\nG0 X1. Y2. Z3.\n")
	if !near(st.Pos[0], 25.4) || !near(st.Pos[1], 50.8) || !near(st.Pos[2], 76.2) {
		t.Errorf("inch: %v", st.Pos)
	}
	if st = state("G21 G91\nG0 X5.\nG0 X5.\n"); st.Known[0] {
		t.Error("incremental move must not make X known")
	}
	if st = state(head + "G81 X10. Y10. Z-5. R5. F100.\nG80\nG0 Z25.\n"); st.CycleActive || st.Motion != Rapid {
		t.Errorf("G80: %+v", st)
	}
	if st = state(head); st.Spindle != SpindleCW {
		t.Error("M3 must start the spindle CW")
	}
	if st = state(head + "M5\n"); st.Spindle != SpindleOff {
		t.Error("M5 must stop the spindle")
	}
	if st = state("G21 G90\nS500 M4\n"); st.Spindle != SpindleCCW {
		t.Error("M4 must start the spindle CCW")
	}
	st = state(head + "M5\nT3\nM6\n")
	if st.ToolLoaded == nil || *st.ToolLoaded != 3 || st.ToolNext != nil || !st.M6Pending {
		t.Errorf("M6: %+v", st)
	}
	if st = state(head + "G1 X10. F100.\nX20.\nY30.\n"); st.Motion != Feed || !near(st.Pos[0], 20) || !near(st.Pos[1], 30) {
		t.Errorf("modal motion: %+v", st)
	}
	if st = state(head + "G0 X10. Y10.\nG4 P1. X50.\n"); !near(st.Pos[0], 10) {
		t.Errorf("dwell moved to %v", st.Pos)
	}
	if st = state(head + "G0 X10. Y10.\nG4 P1.\nX30.\n"); st.Motion != Rapid || !near(st.Pos[0], 30) {
		t.Errorf("after dwell: %+v", st)
	}
	st = state(head + "G0 X10. Y10.\nG81 X20. Y20. Z-5. R3. F100.\n")
	if !near(st.Pos[2], 3) || !near(st.Pos[0], 20) || !st.CycleActive || st.CycleZ == nil || *st.CycleZ != -5 {
		t.Errorf("canned cycle: %+v", st)
	}
}

// ---- reports ----

func TestSeverity(t *testing.T) {
	for _, name := range []string{"info", "warning", "error"} {
		if s, ok := ParseSeverity(name); !ok || s.String() != name {
			t.Errorf("%s: %v %v", name, s, ok)
		}
	}
	if _, ok := ParseSeverity("fatal"); ok {
		t.Error("fatal must not parse")
	}
	if !(Info < Warning && Warning < Error) {
		t.Error("severity order")
	}
	if SeverityOf("GC090") != Info || SeverityOf("GC021") != Warning || SeverityOf("GC999") != Error {
		t.Error("SeverityOf")
	}
}

func TestTextReport(t *testing.T) {
	f := Finding{"GC020", Error, 14, "rapid move in XY below safe Z (Z=2.000 < 5.000)"}
	if got := TextLine(f); got != "GC020 error    line 14  rapid move in XY below safe Z (Z=2.000 < 5.000)" {
		t.Errorf("text line %q", got)
	}
	if got := TextReport([]Finding{f}); got != TextLine(f)+"\n1 finding(s): 1 error(s), 0 warning(s), 0 info\n" {
		t.Errorf("report %q", got)
	}
}

func TestJSONReport(t *testing.T) {
	if got := JSONEscape("a\"b\\c\nd\u0001é"); got != `a\"b\\c\nd\u0001é` {
		t.Errorf("escape %q", got)
	}
	f := Finding{"GC020", Error, 14, "m"}
	j := JSONReport(`x\y.nc`, "p", []Finding{f, f})
	want := "{\"file\":\"x\\\\y.nc\",\"profile\":\"p\",\"findings\":[\n" +
		"  {\"id\":\"GC020\",\"severity\":\"error\",\"line\":14,\"message\":\"m\"},\n" +
		"  {\"id\":\"GC020\",\"severity\":\"error\",\"line\":14,\"message\":\"m\"}\n" +
		"],\"counts\":{\"error\":2,\"warning\":0,\"info\":0}}"
	if j != want {
		t.Errorf("got\n%s\nwant\n%s", j, want)
	}
	if got := JSONReport("f", "p", nil); got != `{"file":"f","profile":"p","findings":[],"counts":{"error":0,"warning":0,"info":0}}` {
		t.Errorf("empty %q", got)
	}
}

func TestRuleTable(t *testing.T) {
	table := RuleTable()
	if len(Rules) != 27 || len(table) != 27 {
		t.Fatalf("%d rules", len(Rules))
	}
	if table[0] != "GC001  error    bad syntax: unknown text, unclosed comment, or line over 256 characters" {
		t.Errorf("first row %q", table[0])
	}
}

func TestNumberFormat(t *testing.T) {
	tests := []struct {
		v          float64
		short, fx3 string
	}{
		{12000, "12000", "12000.000"}, {2.5, "2.5", "2.500"}, {-150, "-150", "-150.000"},
		{0.1, "0.1", "0.100"}, {1e21, "1000000000000000000000", "1000000000000000000000.000"},
		{math.Inf(1), "inf", "inf"}, {math.NaN(), "NaN", "NaN"},
	}
	for _, tc := range tests {
		if num(tc.v) != tc.short || fix3(tc.v) != tc.fx3 {
			t.Errorf("%v: %q %q", tc.v, num(tc.v), fix3(tc.v))
		}
	}
}
