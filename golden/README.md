# Golden cases

The original tool `gcode-safety-linter` is written in Rust. No Rust compiler is on the build machine,
so the original could not run here. The expected outputs come from the outputs that are committed
in the original repository: its README (the demo output from a CI run of 2026-12-04) and its test
`tests/cli.rs`. No expected value was invented.

`inputs/` holds copies of the synthetic sample files of the original (`clean.nc`, `planted.nc`,
`demo_mill.profile`, `bad.profile`).

Each case folder holds:

- `args.txt`: the command-line arguments, one per line.
- `exit.txt`: the expected exit code.
- `stdout.txt`: the exact expected standard output, or
- `stderr_contains.txt`: text lines that standard error must contain.

| Case | Kind | Source of the expected output |
|---|---|---|
| `clean-text` | clean | README and `tests/cli.rs` (exact summary line, exit 0) |
| `planted-text` | planted defects | README "Sample output" block for `planted.nc` (exact, exit 1) |
| `demo` | clean + planted | README "Sample output" block of `demo` (exact, exit 0) |
| `planted-min-error` | edge: severity filter | The 9 `error` lines of the README block plus the summary line that `tests/cli.rs` requires |
| `planted-json` | JSON report | The 15 README findings in the JSON layout that the README and `tests/cli.rs` give (start, end, key order, one exact element) |
| `bad-profile` | edge: bad profile | `tests/cli.rs`: exit 2, and stderr contains `GC100`, `unknown key 'spindle_max'`, and `x_min >= x_max` |

The `planted-min-error` and `planted-json` cases are a mechanical change of form of the committed
`planted.nc` output (filter by severity, and text to JSON). The values are the same.

The trailing blank line after each report in `demo/stdout.txt` comes from the original source
(one empty line after each report).
