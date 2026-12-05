// Command gclint lints 3-axis milling G-code against a machine profile.
// It is a Go port of the Rust tool gcode-safety-linter.
package main

import (
	_ "embed"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"example.com/gcode-safety-linter-go/lint"
)

var (
	//go:embed samples/clean.nc
	cleanSample string
	//go:embed samples/planted.nc
	plantedSample string
	//go:embed samples/demo_mill.profile
	demoProfile string
)

const usage = `usage:
  gclint check FILE.nc --profile PROFILE.txt [--format text|json] [--min-severity info|warning|error]
  gclint profile PROFILE.txt
  gclint rules
  gclint demo`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// cli holds the output streams of one run.
type cli struct {
	out, err io.Writer
}

// run executes one command and returns the exit code:
// 0 = no warning or error, 1 = warnings or errors, 2 = usage or input error.
func run(args []string, stdout, stderr io.Writer) int {
	c := cli{stdout, stderr}
	if len(args) == 0 {
		return c.usageError("give a command")
	}
	switch args[0] {
	case "check":
		return c.check(args[1:])
	case "profile":
		return c.profile(args[1:])
	case "rules":
		for _, line := range lint.RuleTable() {
			fmt.Fprintln(c.out, line)
		}
		return 0
	case "demo":
		return c.demo()
	}
	return c.usageError("give a command")
}

func (c cli) usageError(msg string) int {
	fmt.Fprintf(c.err, "gclint: %s\n%s\n", msg, usage)
	return 2
}

// readText reads a UTF-8 text file.
func readText(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(b) {
		return "", fmt.Errorf("stream did not contain valid UTF-8")
	}
	return string(b), nil
}

func loadProfile(path string) (lint.Profile, error) {
	text, err := readText(path)
	if err != nil {
		return lint.Profile{}, fmt.Errorf("GC100 error    cannot read profile %s: %v", path, err)
	}
	return lint.ParseProfile(text)
}

// exitCode is 1 when a warning or an error is in the list, else 0.
func exitCode(fs []lint.Finding) int {
	for _, f := range fs {
		if f.Severity >= lint.Warning {
			return 1
		}
	}
	return 0
}

func (c cli) check(args []string) int {
	var file, profilePath string
	asJSON := false
	minSev := lint.Info
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--profile" || a == "--format" || a == "--min-severity":
			if i+1 >= len(args) {
				return c.usageError(a + " needs a value")
			}
			i++
			v := args[i]
			switch a {
			case "--profile":
				profilePath = v
			case "--format":
				if v != "text" && v != "json" {
					return c.usageError(fmt.Sprintf("unknown format '%s'", v))
				}
				asJSON = v == "json"
			default:
				s, ok := lint.ParseSeverity(v)
				if !ok {
					return c.usageError(fmt.Sprintf("unknown severity '%s'", v))
				}
				minSev = s
			}
		case strings.HasPrefix(a, "--"):
			return c.usageError("unknown option " + a)
		case file != "":
			return c.usageError("give only one program file")
		default:
			file = a
		}
	}
	if file == "" || profilePath == "" {
		return c.usageError("check needs FILE.nc and --profile PROFILE.txt")
	}

	program, err := readText(file)
	if err != nil {
		fmt.Fprintf(c.err, "gclint: cannot read %s: %v\n", file, err)
		return 2
	}
	p, err := loadProfile(profilePath)
	if err != nil {
		fmt.Fprintln(c.err, err)
		return 2
	}
	var kept []lint.Finding
	for _, f := range lint.Check(program, p) {
		if f.Severity >= minSev {
			kept = append(kept, f)
		}
	}
	if asJSON {
		fmt.Fprintln(c.out, lint.JSONReport(file, profilePath, kept))
	} else {
		fmt.Fprint(c.out, lint.TextReport(kept))
	}
	return exitCode(kept)
}

// profile prints the parsed profile. A bad profile prints GC100 lines to stdout.
func (c cli) profile(args []string) int {
	if len(args) != 1 {
		return c.usageError("profile needs one PROFILE.txt file")
	}
	p, err := loadProfile(args[0])
	if err != nil {
		fmt.Fprintln(c.out, err)
		return 2
	}
	for _, line := range p.Describe() {
		fmt.Fprintln(c.out, line)
	}
	return 0
}

// demo checks the built-in samples and prints both reports. It always exits 0.
func (c cli) demo() int {
	p, err := lint.ParseProfile(demoProfile)
	if err != nil {
		fmt.Fprintln(c.err, err)
		return 2
	}
	for _, s := range []struct{ name, text string }{{"clean.nc", cleanSample}, {"planted.nc", plantedSample}} {
		fmt.Fprintf(c.out, "== %s ==\n%s\n", s.name, lint.TextReport(lint.Check(s.text, p)))
	}
	return 0
}
