package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// lf turns CRLF into LF, so that a checkout with CRLF still compares equal.
func lf(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return lf(string(b))
}

// gclint runs the CLI in-process. It returns the exit code, stdout, and stderr.
func gclint(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// TestGolden runs each case in golden/ and compares it with the saved output
// of the original tool.
func TestGolden(t *testing.T) {
	dirs, err := filepath.Glob(filepath.Join("golden", "*", "args.txt"))
	if err != nil || len(dirs) < 3 {
		t.Fatalf("want 3 or more golden cases, got %d (%v)", len(dirs), err)
	}
	for _, argsFile := range dirs {
		dir := filepath.Dir(argsFile)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			args := strings.Fields(readFile(t, argsFile))
			wantCode, err := strconv.Atoi(strings.TrimSpace(readFile(t, filepath.Join(dir, "exit.txt"))))
			if err != nil {
				t.Fatal(err)
			}
			code, out, errOut := gclint(args...)
			if code != wantCode {
				t.Errorf("exit code %d, want %d\nstdout:\n%s\nstderr:\n%s", code, wantCode, out, errOut)
			}
			if _, err := os.Stat(filepath.Join(dir, "stdout.txt")); err == nil {
				if want := readFile(t, filepath.Join(dir, "stdout.txt")); out != want {
					t.Errorf("stdout differs\n--- got\n%s--- want\n%s", out, want)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, "stderr_contains.txt")); err == nil {
				for _, want := range strings.Split(strings.TrimSpace(readFile(t, filepath.Join(dir, "stderr_contains.txt"))), "\n") {
					if !strings.Contains(errOut, want) {
						t.Errorf("stderr has no %q\nstderr:\n%s", want, errOut)
					}
				}
			}
		})
	}
}

func TestInputErrors(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.nc")
	notUTF8 := filepath.Join(dir, "bad.nc")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(notUTF8, []byte{0xff, 0xfe, 'G', '0'}, 0o644); err != nil {
		t.Fatal(err)
	}
	const prof = "samples/demo_mill.profile"
	tests := []struct {
		name string
		args []string
		code int
	}{
		{"no command", nil, 2},
		{"unknown command", []string{"lint"}, 2},
		{"missing program file", []string{"check", "samples/no-such-file.nc", "--profile", prof}, 2},
		{"missing profile file", []string{"check", "samples/clean.nc", "--profile", "samples/none.profile"}, 2},
		{"no profile option", []string{"check", "samples/clean.nc"}, 2},
		{"option with no value", []string{"check", "samples/clean.nc", "--profile"}, 2},
		{"bad format value", []string{"check", "samples/clean.nc", "--profile", prof, "--format", "xml"}, 2},
		{"bad severity value", []string{"check", "samples/clean.nc", "--profile", prof, "--min-severity", "fatal"}, 2},
		{"wrong option", []string{"check", "samples/clean.nc", "--profile", prof, "--strict"}, 2},
		{"two program files", []string{"check", "samples/clean.nc", "samples/planted.nc", "--profile", prof}, 2},
		{"file not UTF-8", []string{"check", notUTF8, "--profile", prof}, 2},
		// An empty program has no M2 or M30: GC040 is a warning, so exit 1.
		{"empty program", []string{"check", empty, "--profile", prof}, 1},
		{"profile needs one file", []string{"profile"}, 2},
		{"bad profile", []string{"profile", "samples/bad.profile"}, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if code, out, errOut := gclint(tc.args...); code != tc.code {
				t.Errorf("exit code %d, want %d\nstdout:\n%s\nstderr:\n%s", code, tc.code, out, errOut)
			}
		})
	}
}

func TestEmptyProgramReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.nc")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_, out, _ := gclint("check", path, "--profile", "samples/demo_mill.profile")
	want := "GC040 warning  line 0  no M2 or M30 at the end of the program\n" +
		"1 finding(s): 0 error(s), 1 warning(s), 0 info\n"
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

func TestUsageGoesToStderr(t *testing.T) {
	code, out, errOut := gclint("check", "--bogus")
	if code != 2 || out != "" || !strings.HasPrefix(errOut, "gclint: unknown option --bogus\nusage:") {
		t.Errorf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestDemo(t *testing.T) {
	code, out, _ := gclint("demo")
	if code != 0 {
		t.Fatalf("demo exit code %d, want 0", code)
	}
	for _, want := range []string{"== clean.nc ==\n0 finding(s)", "== planted.nc ==", "15 finding(s): 9 error(s), 5 warning(s), 1 info"} {
		if !strings.Contains(out, want) {
			t.Errorf("demo output has no %q", want)
		}
	}
}

func TestRulesCommand(t *testing.T) {
	code, out, _ := gclint("rules")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || len(lines) != 27 {
		t.Fatalf("code %d, %d lines; want 0 and 27", code, len(lines))
	}
	if lines[8] != "GC020  error    G0 move that changes X or Y while the start or end Z is below safe_z" {
		t.Errorf("line 9 is %q", lines[8])
	}
}

func TestProfileCommand(t *testing.T) {
	code, out, _ := gclint("profile", "samples/demo_mill.profile")
	want := strings.Join([]string{
		"max_feed = 5000", "max_spindle = 12000", "min_spindle = 100", "name = DEMO-MILL-3AX",
		"safe_z = 5", "tools = 1-20", "units = mm", "x_max = 500", "x_min = 0",
		"y_max = 300", "y_min = 0", "z_max = 100", "z_min = -150",
	}, "\n") + "\n"
	if code != 0 || out != want {
		t.Errorf("code %d, got\n%s\nwant\n%s", code, out, want)
	}
	// A bad profile prints the GC100 lines on stdout.
	code, out, _ = gclint("profile", "samples/bad.profile")
	if code != 2 || !strings.Contains(out, "GC100 error    line 14  unknown key 'spindle_max'") ||
		!strings.Contains(out, "GC100 error    x_min >= x_max (600 >= 500)") {
		t.Errorf("code %d, out:\n%s", code, out)
	}
}

func TestMinSeverity(t *testing.T) {
	tests := []struct {
		min  string
		sum  string
		code int
	}{
		{"info", "15 finding(s): 9 error(s), 5 warning(s), 1 info", 1},
		{"warning", "14 finding(s): 9 error(s), 5 warning(s), 0 info", 1},
		{"error", "9 finding(s): 9 error(s), 0 warning(s), 0 info", 1},
	}
	for _, tc := range tests {
		t.Run(tc.min, func(t *testing.T) {
			code, out, _ := gclint("check", "samples/planted.nc", "--profile", "samples/demo_mill.profile", "--min-severity", tc.min)
			if code != tc.code || !strings.Contains(out, tc.sum) {
				t.Errorf("code %d, out:\n%s", code, out)
			}
		})
	}
	// Info findings alone do not make exit code 1.
	path := filepath.Join(t.TempDir(), "info.nc")
	if err := os.WriteFile(path, []byte("G21 G90\nO100\nM30\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := gclint("check", path, "--profile", "samples/demo_mill.profile"); code != 0 {
		t.Errorf("info only: code %d, out:\n%s", code, out)
	}
}
