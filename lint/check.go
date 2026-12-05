package lint

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

// eps is a small margin for float compares, in profile units.
const eps = 1e-9

var (
	gSupported = []int{0, 1, 2, 3, 4, 17, 20, 21, 40, 41, 42, 43, 49, 54, 80, 81, 82, 83, 90, 91, 94}
	mSupported = []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 30}
)

// Motion is the active motion mode (modal group 1).
type Motion int

const (
	Idle   Motion = iota // no motion mode (start, or after G80)
	Rapid                // G0
	Feed                 // G1
	ArcCW                // G2
	ArcCCW               // G3
	Cycle                // G81, G82, or G83
)

// Comp is the cutter compensation mode.
type Comp int

const (
	CompOff Comp = iota
	CompLeft
	CompRight
)

// Spindle is the spindle state.
type Spindle int

const (
	SpindleOff Spindle = iota
	SpindleCW
	SpindleCCW
)

// State is the modal state. Positions and feeds are in profile units.
// A nil pointer means "not set".
type State struct {
	Pos         [3]float64 // X, Y, Z (program coordinates equal machine coordinates)
	Known       [3]bool    // true after the first absolute move on that axis
	Motion      Motion
	Units       Units // program units (G20 or G21)
	Incremental bool  // G91 is active
	Comp        Comp
	TLO         bool // G43 is active
	CycleActive bool
	Spindle     Spindle
	S           *float64 // last S word (rev/min)
	F           *float64 // last F word, in profile units per minute
	ToolLoaded  *float64
	ToolNext    *float64 // last T word since the last M6
	UnitsSet    bool
	DistanceSet bool
	DSet        bool // a D word was seen on this line or before
	HSinceM6    bool // a G43 with an H word was seen since the last M6
	M6Pending   bool // an M6 was done and no G1, G2, or G3 move came after it yet
	RPlane      *float64
	CycleZ      *float64
}

// scale converts program units to profile units.
func (s *State) scale(profile Units) float64 {
	switch {
	case s.Units == Inch && profile == MM:
		return 25.4
	case s.Units == MM && profile == Inch:
		return 1 / 25.4
	}
	return 1
}

func ptr(v float64) *float64 { return &v }

// Check lints a program. Findings are sorted by line.
func Check(text string, p Profile) []Finding {
	fs, _ := Run(text, p)
	return fs
}

// Run lints a program and also returns the final modal state.
func Run(text string, p Profile) ([]Finding, State) {
	c := &checker{p: p, st: State{Units: p.Units}, firstMotion: true}
	lines := SplitLines(text)
	for i, raw := range lines {
		c.line(i+1, raw)
		if c.ended {
			break
		}
	}
	if !c.ended {
		c.add("GC040", len(lines), "no M2 or M30 at the end of the program")
		c.endChecks(len(lines), "program end")
	}
	sort.SliceStable(c.out, func(i, j int) bool { return c.out[i].Line < c.out[j].Line })
	return c.out, c.st
}

type checker struct {
	p           Profile
	st          State
	out         []Finding
	seen090     []string // GC090 kinds already reported
	firstMotion bool
	warned031   bool
	ended       bool
}

// lineWords gives access to the words of one line by letter.
type lineWords []Word

// get gives the value of the first word with this letter.
func (ws lineWords) get(letter rune) (float64, bool) {
	for _, w := range ws {
		if w.Letter == letter {
			return w.Value, true
		}
	}
	return 0, false
}

func (ws lineWords) has(letter rune) bool {
	_, ok := ws.get(letter)
	return ok
}

// add records a finding. Each rule fires once per line.
func (c *checker) add(id string, line int, msg string) {
	for _, f := range c.out {
		if f.ID == id && f.Line == line {
			return
		}
	}
	c.out = append(c.out, Finding{id, SeverityOf(id), line, msg})
}

// info090 reports each unsupported kind once per program.
func (c *checker) info090(line int, kind string) {
	if slices.Contains(c.seen090, kind) {
		return
	}
	c.seen090 = append(c.seen090, kind)
	c.add("GC090", line, kind+" is not supported; envelope checks may be wrong from this line on")
}

func (c *checker) line(n int, raw string) {
	lx := LexLine(raw)
	for _, kind := range lx.Unsupported {
		c.info090(n, kind)
	}
	for _, e := range lx.Errors {
		c.add(e.ID, n, e.Msg)
	}
	// A line with a syntax error does not run.
	if len(lx.Errors) > 0 || len(lx.Words) == 0 {
		return
	}
	c.exec(n, lineWords(lx.Words))
}

// codes sorts the G and M words of a line into supported codes,
// GC090 kinds, and GC002 errors.
func (c *checker) codes(n int, words lineWords) (gs, ms []int) {
	for _, w := range words {
		if w.Letter != 'G' && w.Letter != 'M' {
			continue
		}
		code, ok := CodeNumber(w.Value)
		switch {
		case !ok:
			c.add("GC002", n, w.Text+" is not in the supported code list")
		case w.Letter == 'G' && slices.Contains(gSupported, code):
			gs = append(gs, code)
		case w.Letter == 'G' && (code == 18 || code == 19):
			c.info090(n, "G18/G19 plane selection")
		case w.Letter == 'G' && (code == 93 || code == 95):
			c.info090(n, "G93/G95 feed mode")
		case w.Letter == 'G' && code >= 55 && code <= 59:
			c.info090(n, "work offset G55 to G59")
		case w.Letter == 'M' && slices.Contains(mSupported, code):
			ms = append(ms, code)
		case w.Letter == 'M' && code == 98:
			c.info090(n, "M98 subprogram call")
		default:
			c.add("GC002", n, w.Text+" is not in the supported code list")
		}
	}
	return gs, ms
}

// exec runs one line in this order: units and distance, F S T, M6, spindle,
// coolant, G40 to G49, motion, program end.
func (c *checker) exec(n int, words lineWords) {
	gs, ms := c.codes(n, words)
	g := func(code int) bool { return slices.Contains(gs, code) }
	m := func(code int) bool { return slices.Contains(ms, code) }
	st := &c.st

	// 1. Units and distance mode.
	if g(20) {
		st.Units, st.UnitsSet = Inch, true
	}
	if g(21) {
		st.Units, st.UnitsSet = MM, true
	}
	if g(90) {
		st.Incremental, st.DistanceSet = false, true
	}
	if g(91) {
		st.Incremental, st.DistanceSet = true, true
	}
	k := st.scale(c.p.Units)

	// 2. F, S, T, and D.
	if f, ok := words.get('F'); ok {
		feed := f * k
		if feed > c.p.MaxFeed+eps {
			c.add("GC010", n, fmt.Sprintf("feed %s is above max_feed %s", fix3(feed), fix3(c.p.MaxFeed)))
		}
		st.F = ptr(feed)
	}
	if s, ok := words.get('S'); ok {
		if s > c.p.MaxSpindle+eps {
			c.add("GC012", n, fmt.Sprintf("spindle speed S%s is above max_spindle %s", num(s), num(c.p.MaxSpindle)))
		}
		st.S = ptr(s)
	}
	if t, ok := words.get('T'); ok {
		lo, hi := c.p.ToolMin, c.p.ToolMax
		if t != math.Trunc(t) || t < lo || t > hi {
			c.add("GC045", n, fmt.Sprintf("tool T%s is outside the tool range %s-%s", num(t), num(lo), num(hi)))
		}
		st.ToolNext = ptr(t)
	}
	if words.has('D') {
		st.DSet = true
	}

	// 3. Tool change.
	if m(6) {
		c.toolChange(n)
	}

	// 4. Spindle.
	if m(3) || m(4) {
		st.Spindle = SpindleCCW
		if m(3) {
			st.Spindle = SpindleCW
		}
		minS := c.p.MinSpindle
		switch {
		case st.S == nil:
			c.add("GC013", n, "spindle on with no S word")
		case *st.S < minS-eps:
			c.add("GC013", n, fmt.Sprintf("spindle on with S%s below min_spindle %s", num(*st.S), num(minS)))
		}
	}
	if m(5) {
		st.Spindle = SpindleOff
	}

	// 5. Coolant (M7, M8, M9) has no rule. Cutter compensation and tool length offset.
	if g(40) {
		st.Comp = CompOff
	}
	if g(41) || g(42) {
		st.Comp = CompRight
		if g(41) {
			st.Comp = CompLeft
		}
		if !st.DSet {
			c.add("GC046", n, "G41/G42 with no D word on this line or before")
		}
	}
	if g(43) {
		st.TLO = true
		if words.has('H') {
			st.HSinceM6 = true
		}
	}
	if g(49) {
		st.TLO = false
	}

	// 6. Motion. G4 (dwell) does not move. Motion with no axis word does nothing.
	c.setMotion(n, gs)
	if (words.has('X') || words.has('Y') || words.has('Z')) && !g(4) {
		c.move(n, words, k)
	}

	// 7. Program end.
	if m(2) || m(30) {
		c.endChecks(n, "program end")
		c.ended = true
	}
}

func (c *checker) toolChange(n int) {
	st := &c.st
	if st.Spindle != SpindleOff {
		c.add("GC043", n, "M6 with the spindle on (no M5 before it)")
	}
	if st.ToolNext == nil {
		c.add("GC044", n, "M6 with no T word since the last M6")
	}
	c.endChecks(n, "M6")
	st.ToolLoaded, st.ToolNext = st.ToolNext, nil
	st.HSinceM6 = false
	st.M6Pending = true
}

// endChecks runs GC041 and GC042 at M6 and at program end.
func (c *checker) endChecks(n int, at string) {
	if c.st.Comp != CompOff {
		c.add("GC041", n, "cutter compensation G41/G42 still active at "+at)
	}
	if c.st.CycleActive {
		c.add("GC042", n, "canned cycle still active at "+at+" (no G80)")
	}
}

func (c *checker) setMotion(n int, gs []int) {
	st := &c.st
	for _, code := range gs {
		var mo Motion
		switch {
		case code <= 3:
			mo = Rapid + Motion(code)
		case code == 80:
			mo = Idle
		case code >= 81 && code <= 83:
			mo = Cycle
		default:
			continue
		}
		if st.CycleActive && mo != Cycle {
			if code <= 1 {
				c.add("GC042", n, fmt.Sprintf("canned cycle still active before G%d (no G80)", code))
			}
			st.CycleActive, st.RPlane, st.CycleZ = false, nil, nil
		}
		if mo == Cycle {
			st.CycleActive = true
		}
		st.Motion = mo
	}
}

// belowSafe formats the "(Z=... < safe_z)" part of GC020 and GC021.
func (c *checker) belowSafe(z float64) string {
	return fmt.Sprintf("(Z=%s < %s)", fix3(z), fix3(c.p.SafeZ))
}

func (c *checker) move(n int, words lineWords, k float64) {
	st := &c.st
	motion := st.Motion
	if motion == Idle {
		return
	}
	if c.firstMotion {
		c.firstMotion = false
		if !st.UnitsSet {
			c.add("GC050", n, fmt.Sprintf("no G20 or G21 before the first motion (%s assumed)", c.p.Units))
		}
		if !st.DistanceSet {
			c.add("GC051", n, "no G90 or G91 before the first motion (G90 assumed)")
		}
	}

	absolute := !st.Incremental
	start, startKnown := st.Pos, st.Known
	end, known := start, startKnown
	for a, letter := range []rune{'X', 'Y', 'Z'} {
		// In a canned cycle the Z word is the hole bottom, not the end point.
		if motion == Cycle && a == 2 {
			continue
		}
		v, ok := words.get(letter)
		if !ok {
			continue
		}
		if absolute {
			end[a], known[a] = v*k, true
			continue
		}
		end[a] = start[a] + v*k
		if !startKnown[a] && !c.warned031 {
			c.warned031 = true
			c.add("GC031", n, fmt.Sprintf("incremental %c move before any absolute %c position", letter, letter))
		}
	}
	xyMoves := false
	for a := 0; a < 2; a++ {
		if math.Abs(end[a]-start[a]) > eps || known[a] != startKnown[a] {
			xyMoves = true
		}
	}

	safe := c.p.SafeZ
	var extraXY []Point
	var extraZ *float64
	switch motion {
	case Rapid:
		if xyMoves {
			var low *float64
			if startKnown[2] && start[2] < safe-eps {
				low = ptr(start[2])
			}
			if known[2] && end[2] < safe-eps && (low == nil || end[2] < *low) {
				low = ptr(end[2])
			}
			if low != nil {
				c.add("GC020", n, "rapid move in XY below safe Z "+c.belowSafe(*low))
			}
		}
		if words.has('Z') && known[2] && end[2] < safe-eps {
			c.add("GC021", n, "rapid move ends below safe Z "+c.belowSafe(end[2]))
		}
	case Feed, ArcCW, ArcCCW:
		if st.F == nil || *st.F <= eps {
			c.add("GC011", n, "G1/G2/G3 move with F unset or F = 0")
		}
		if st.Spindle == SpindleOff {
			c.add("GC014", n, "G1/G2/G3 move with the spindle off")
		}
		if st.M6Pending {
			st.M6Pending = false
			if !(st.TLO && st.HSinceM6) {
				tool := "no tool"
				if st.ToolLoaded != nil {
					tool = "T" + num(*st.ToolLoaded)
				}
				c.add("GC047", n, fmt.Sprintf("first cutting move after M6 (%s) with no G43 H since that M6", tool))
			}
		}
		if motion != Feed {
			extraXY = c.arc(n, words, k, start, end)
		}
	case Cycle:
		// The move to X/Y happens at the current Z.
		if xyMoves && startKnown[2] && start[2] < safe-eps {
			c.add("GC020", n, "rapid move in XY below safe Z "+c.belowSafe(start[2]))
		}
		if r, ok := words.get('R'); ok {
			if absolute {
				st.RPlane = ptr(r * k)
			} else {
				st.RPlane = ptr(start[2] + r*k)
			}
			known[2] = absolute || startKnown[2]
		}
		if z, ok := words.get('Z'); ok {
			base := start[2]
			if st.RPlane != nil {
				base = *st.RPlane
			}
			if absolute {
				st.CycleZ = ptr(z * k)
			} else {
				st.CycleZ = ptr(base + z*k)
			}
		}
		// The drill goes to the bottom, then retracts to R.
		if st.RPlane != nil {
			end[2] = *st.RPlane
		}
		if known[2] {
			extraZ = st.CycleZ
		}
	}

	c.envelope(n, end, known, extraXY, extraZ)
	st.Pos, st.Known = end, known
}

// arc runs GC060, GC061, and GC062. It returns the axis-extreme points on the arc.
func (c *checker) arc(n int, words lineWords, k float64, start, end [3]float64) []Point {
	cw := c.st.Motion == ArcCW
	tol := 0.01
	if c.p.Units == Inch {
		tol = 0.0005
	}
	s, e := Point{start[0], start[1]}, Point{end[0], end[1]}
	i, hasI := words.get('I')
	j, hasJ := words.get('J')
	if hasI || hasJ {
		center := Point{s.X + i*k, s.Y + j*k}
		r0, r1 := Dist(s, center), Dist(e, center)
		if math.Abs(r0-r1) > tol {
			c.add("GC061", n, fmt.Sprintf("arc start radius %s and end radius %s differ", fix3(r0), fix3(r1)))
		}
		return Extremes(s, e, center, cw)
	}
	r, hasR := words.get('R')
	switch {
	case !hasR:
		c.add("GC060", n, "G2/G3 with neither I/J nor R")
	case math.Abs(r) < eps:
		c.add("GC060", n, "G2/G3 with R = 0")
	default:
		center, err := CenterFromR(s, e, r*k, cw, tol)
		if err != nil {
			c.add("GC062", n, err.Error())
			return nil
		}
		return Extremes(s, e, center, cw)
	}
	return nil
}

// envelope runs GC030: end point, arc extremes, and hole bottom must be inside
// the envelope. An axis whose position is not known is not checked.
func (c *checker) envelope(n int, end [3]float64, known [3]bool, extraXY []Point, extraZ *float64) {
	type axisValue struct {
		axis int
		v    float64
	}
	var pts []axisValue
	for a, v := range end {
		if known[a] {
			pts = append(pts, axisValue{a, v})
		}
	}
	for _, p := range extraXY {
		if known[0] {
			pts = append(pts, axisValue{0, p.X})
		}
		if known[1] {
			pts = append(pts, axisValue{1, p.Y})
		}
	}
	if extraZ != nil {
		pts = append(pts, axisValue{2, *extraZ})
	}
	var msgs []string
	for _, pt := range pts {
		lo, hi := c.p.Min[pt.axis], c.p.Max[pt.axis]
		if pt.v >= lo-eps && pt.v <= hi+eps {
			continue
		}
		msg := fmt.Sprintf("%c=%s is outside the envelope %s to %s", "XYZ"[pt.axis], fix3(pt.v), fix3(lo), fix3(hi))
		if !slices.Contains(msgs, msg) {
			msgs = append(msgs, msg)
		}
	}
	if len(msgs) > 0 {
		c.add("GC030", n, strings.Join(msgs, "; "))
	}
}
