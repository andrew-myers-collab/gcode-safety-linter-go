# gclint (Go): G-code safety linter

[![ci](https://github.com/andrew-myers-collab/gcode-safety-linter-go/actions/workflows/ci.yml/badge.svg)](https://github.com/andrew-myers-collab/gcode-safety-linter-go/actions/workflows/ci.yml)

## Problem

A CNC program can have errors that operators often find only at the machine:

- a feed or spindle speed above the machine limit
- a rapid move across the part below the safe height
- a cutter compensation or canned cycle that the program does not cancel
- a move outside the machine travel

`gclint` reads a 3-axis milling G-code program and a machine profile. It tracks the modal state
line by line. It reports each finding with a rule ID, a line number, and a severity before the
program goes to the machine.

This repository is a Go port (standard library only) of the Rust tool `gcode-safety-linter`.
It has the same rules, rule IDs, messages, rounding, report formats, and exit codes, so that a
reader can compare the two implementations.

## Quick start

Requires Go 1.22 or later.

```
go run . demo
go run . check samples/planted.nc --profile samples/demo_mill.profile
go run . check samples/planted.nc --profile samples/demo_mill.profile --format json
go run . check samples/planted.nc --profile samples/demo_mill.profile --min-severity error
go run . profile samples/demo_mill.profile
go run . rules
go test ./...
```

Exit codes:

- 0: no error and no warning (info findings are allowed)
- 1: one or more warnings or errors
- 2: usage error, a file that the tool cannot read, or a bad profile (GC100)

`--min-severity` removes lower findings from the report. The exit code and the summary use only
the findings in the report.

## Sample output

Output of `demo` for the synthetic samples. This text is the committed output of the original
(see `golden/README.md`); the golden test `golden/demo` requires the port to print it byte for byte.

```
== clean.nc ==
0 finding(s): 0 error(s), 0 warning(s), 0 info

== planted.nc ==
GC011 error    line 10  G1/G2/G3 move with F unset or F = 0
GC010 error    line 11  feed 8000.000 is above max_feed 5000.000
GC012 error    line 13  spindle speed S15000 is above max_spindle 12000
GC014 error    line 16  G1/G2/G3 move with the spindle off
GC020 error    line 19  rapid move in XY below safe Z (Z=2.000 < 5.000)
GC021 warning  line 20  rapid move ends below safe Z (Z=-3.000 < 5.000)
GC030 error    line 22  X=600.000 is outside the envelope 0.000 to 500.000
GC061 error    line 25  arc start radius 5.000 and end radius 15.000 differ
GC062 error    line 26  R arc chord 20.000 is longer than 2|R| = 10.000
GC041 warning  line 30  cutter compensation G41/G42 still active at M6
GC042 warning  line 35  canned cycle still active before G0 (no G80)
GC043 warning  line 37  M6 with the spindle on (no M5 before it)
GC045 error    line 38  tool T25 is outside the tool range 1-20
GC090 info     line 39  macro variable (#) is not supported; envelope checks may be wrong from this line on
GC040 warning  line 40  no M2 or M30 at the end of the program
15 finding(s): 9 error(s), 5 warning(s), 1 info
```

The JSON form is
`{"file":...,"profile":...,"findings":[{"id","severity","line","message"}],"counts":{"error":n,"warning":n,"info":n}}`,
with one finding per line.

## Profile format

One `key = value` per line. Text after `#` is a comment. Blank lines are ignored. An unknown key is GC100.
All keys are necessary, except `name`. Each `min` must be less than its `max`.

```
name = DEMO-MILL-3AX
units = mm            # mm or inch; envelope, safe_z, feeds are in these units
x_min = 0.0
x_max = 500.0
y_min = 0.0
y_max = 300.0
z_min = -150.0
z_max = 100.0
safe_z = 5.0          # program coordinates (G54 assumed zero offset)
max_feed = 5000       # units per minute
min_spindle = 100
max_spindle = 12000   # rev/min
tools = 1-20
```

## Rules

Each rule fires a maximum of one time per line. `go run . rules` prints the table.

| ID | Severity | Rule |
|---|---|---|
| GC001 | error | bad syntax: unknown text, unclosed comment, or line over 256 characters |
| GC002 | error | G or M code not in the supported list |
| GC003 | error | duplicate word, or two codes of one modal group on a line |
| GC010 | error | F above max_feed (after unit conversion) |
| GC011 | error | G1, G2, or G3 move with F unset or F = 0 |
| GC012 | error | S above max_spindle |
| GC013 | warning | spindle on (M3 or M4) with S below min_spindle or unset |
| GC014 | error | G1, G2, or G3 move with the spindle off |
| GC020 | error | G0 move that changes X or Y while the start or end Z is below safe_z |
| GC021 | warning | G0 move whose end Z is below safe_z (rapid plunge) |
| GC030 | error | end point or arc extreme outside the machine envelope |
| GC031 | warning | incremental move before any absolute move on that axis |
| GC040 | warning | no M2 or M30 at the end of the program |
| GC041 | warning | cutter compensation (G41 or G42) still active at M6 or at program end |
| GC042 | warning | canned cycle still active (no G80) at M6, at program end, or before G0 or G1 |
| GC043 | warning | M6 with the spindle on (no M5 before it) |
| GC044 | error | M6 with no T word since the last M6 |
| GC045 | error | T outside the profile tool range |
| GC046 | warning | G41 or G42 with no D word on that line or before |
| GC047 | warning | first G1, G2, or G3 move after M6 with no G43 H since that M6 |
| GC050 | warning | no G20 or G21 before the first motion (profile units assumed) |
| GC051 | warning | no G90 or G91 before the first motion (G90 assumed) |
| GC060 | error | G2 or G3 with neither I/J nor R, or with R = 0 |
| GC061 | error | I/J arc start and end radius differ by more than 0.01 mm (0.0005 inch) |
| GC062 | error | R arc whose chord is longer than 2\|R\| |
| GC090 | info | unsupported feature; envelope checks may be wrong from that line on (one time per kind) |
| GC100 | error | bad machine profile: missing key, bad number, min >= max, or unknown key |

Supported G codes: 0, 1, 2, 3, 4, 17, 20, 21, 40, 41, 42, 43, 49, 54, 80, 81, 82, 83, 90, 91, 94.
Supported M codes: 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 30.
G18, G19, G93, G95, G55 to G59, M98, `#` variables, and O-words give GC090. Other codes give GC002.

Execution order on one line (simplified from NIST RS274NGC): units and distance codes; F, S, T;
M6; M3, M4, M5; coolant; G40 to G49; motion; M2 and M30. The tool does not read lines after M2 or
M30. A line with a GC001 or GC003 error does not run.

## Design notes

- Layout. `main.go` holds the command line. Package `lint` holds the lexer (`lex.go`), the profile
  reader (`profile.go`), the modal-state checker (`check.go`), the arc geometry (`arc.go`), and the
  rule table and reports (`report.go`).
- Go idiom. The CLI is a `run(args, stdout, stderr) int` function, so that tests call it in-process.
  "Not set" values (last S, last F, tool, R plane) are `*float64` pointers. The sample files for
  `demo` are put into the binary with `embed`. Tests are table-driven.
- Number format. The original prints numbers in two forms: shortest form with no exponent
  (`S15000`, `1-20`) and three decimals (`2.000`). The port uses `strconv.FormatFloat` with
  precision -1 and 3, and spells infinity and NaN as the original does.
- JSON by hand. The JSON report is written by hand to keep the key order and the one-finding-per-line
  layout of the original. Only `"`, `\`, and control characters are escaped.
- No simulation. The tool follows the modal state and the end points of each move. It does not
  remove material and it does not model the tool, the holder, or the fixture.
- Coordinates. The G54 offset is assumed zero, so program coordinates are machine coordinates.
- Arc extremes. For each G2 or G3 move, the points center +/- r on X and on Y that lie on the swept
  angle are checked against the envelope. Negative R gives the arc that is more than 180 degrees.
  A helical Z move is linear.
- Canned cycles. The move to X/Y occurs at the current Z. The drill goes to Z, then retracts to R.
  G99 is not supported.
- Block delete. A `/` line is read as if the block delete switch is off.

## Differences from the original

- Language and build: Go standard library instead of Rust. The commands are `go run . <command>`
  instead of `cargo run --quiet -- <command>`. All four commands (`check`, `profile`, `rules`,
  `demo`) are ported. No rule was left out.
- Error text of the operating system: when a file cannot be read, the message after the path comes
  from Go, not from Rust (for example `open x.nc: The system cannot find the file specified.`).
  The exit code (2) is the same.
- An empty string as the program file or the profile path gives a usage error in the port. In the
  original it gives a read error. Both give exit code 2.
- The original has no HTML, SVG, or web output, so nothing of that kind was left out.

## Limits

These items are out of scope (the same as the original):

- lathe programs (diameter mode, G96 constant surface speed)
- 4th and 5th axis
- macros and variables (`#`), subprograms (M98, M99, O-calls), and loops
- G18 and G19 arcs
- work offsets other than G54, and offset tables
- G93 and G95 feed modes
- cutter compensation geometry and gouge checks
- tool, holder, or fixture collision
- material removal simulation
- controller-specific dialects
- toolpath drawings (SVG) and time estimates
- edits or fixes to the program
- any connection to a machine

Synthetic programs only. This tool does not replace a prove-out at the machine, and a clean report
does not mean a program is safe.

All data is synthetic. The machine profile, the programs, and the part numbers are not real.

## References

- ISO 6983-1:2009, Numerical control of machines - Program format and definitions of address words - Part 1 (Edition 2).
- Kramer, Proctor, Messina, "The NIST RS274NGC Interpreter - Version 3", NISTIR 6556, August 2000.

## License

MIT. See `LICENSE`.
