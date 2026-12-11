package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astr4liteEx/report-plugins/internal/reporttest"
)

// fake writes a checker plugin report-<name> into dir: its --describe answer
// (with requires overridden by req), then body for a run.
func fake(t *testing.T, dir, name, req, body string) {
	t.Helper()
	if req == "" {
		req = `{"schema_versions":{"problem":{"min":1,"max":1}},"format":{"min":2,"max":2}}`
	}
	script := "#!/bin/sh\nif [ \"$1\" = --describe ]; then\n  echo '{\"summary\":\"fake\",\"usage\":\"report " + name + "\",\"version\":\"1\",\"output\":\"records\",\"roles\":[\"checker\"],\"requires\":" + req + "}'\n  exit 0\nfi\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "report-"+name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

const problem = `{"kind":"problem","path":"findings/xss-search.md","line":1,"rule":"%s/x","level":"%s","message":"m","command":"%s"}`

func rec(name, level string) string {
	return strings.ReplaceAll(strings.ReplaceAll(strings.Replace(problem, "%s", name, 1), "\"%s\",\"message\"", "\""+level+"\",\"message\""), "%s", name)
}

// gate sets x-check.checkers in the fixture report's report.yaml: a list such
// as [lint, secrets], or [] for "whatever is installed".
func gate(t *testing.T, list string) {
	t.Helper()
	f, err := os.OpenFile("report.yaml", os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("x-check:\n  checkers: " + list + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// clean removes the fixture's planted validate error (S-99).
func clean(t *testing.T) {
	t.Helper()
	b, err := os.ReadFile("findings/tls-weak.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("findings/tls-weak.md", bytes.ReplaceAll(b, []byte("S-99"), []byte("S-12")), 0o644); err != nil {
		t.Fatal(err)
	}
}

// checkRun runs report-check in a fixture copy with only the fakes as
// plugins on PATH (report itself from the test report).
func checkRun(t *testing.T, setup func(dir string), args ...string) (int, string, string) {
	t.Helper()
	report := reporttest.ReportBin(t)
	reporttest.Report(t)
	dir := t.TempDir()
	setup(dir)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+filepath.Dir(report)+string(os.PathListSeparator)+"/usr/bin:/bin")
	t.Setenv("REPORT_BIN", report)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), description(), args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestOrderAndPassThrough(t *testing.T) {
	code, out, stderr := checkRun(t, func(dir string) {
		gate(t, "[]")
		fake(t, dir, "zz", "", "echo '"+rec("zz", "warning")+"'; echo 'report-zz: note' >&2")
		fake(t, dir, "aa", "", "echo '"+rec("aa", "warning")+"'")
	})
	// validate's error (S-99) first, then aa, then zz, records unchanged.
	v, a, z := strings.Index(out, `"command":"validate"`), strings.Index(out, rec("aa", "warning")), strings.Index(out, rec("zz", "warning"))
	if code != 1 || v < 0 || a < v || z < a {
		t.Errorf("exit %d, order %d %d %d:\n%s\n%s", code, v, a, z, out, stderr)
	}
	if !strings.Contains(stderr, "report-zz: note\n") {
		t.Errorf("stderr not forwarded: %s", stderr)
	}
}

func TestFailuresDontStopOthers(t *testing.T) {
	code, out, stderr := checkRun(t, func(dir string) {
		gate(t, "[]")
		fake(t, dir, "broken", "", "echo 'report-broken: rumdl not found' >&2; exit 3")
		fake(t, dir, "hangs", "", "sleep 30")
		fake(t, dir, "noisy", "", "echo 'Loading...'; echo '"+rec("noisy", "warning")+"'; echo oops")
		fake(t, dir, "future", `{"schema_versions":{"problem":{"min":9,"max":9}}}`, "echo '"+rec("future", "error")+"'")
		fake(t, dir, "fine", "", "true")
	}, "--timeout", "2s")
	if code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
	for _, want := range []string{
		`"rule":"check/checkerFailed","level":"error","message":"report broken couldn't check: exit 3: report-broken: rumdl not found"`,
		`"message":"report hangs couldn't check: timed out after 2s"`,
		`"rule":"check/badOutput","level":"warning","message":"report noisy printed 2 lines that aren't records; left out"`,
		rec("noisy", "warning"),
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in\n%s\n%s", want, out, stderr)
		}
	}
	if strings.Contains(out, "future/x") {
		t.Error("ran an incompatible checker")
	}
}

func TestStrictAndSettings(t *testing.T) {
	setup := func(dir string) {
		fake(t, dir, "warns", "", "echo '"+rec("warns", "warning")+"'")
		fake(t, dir, "other", "", "echo '"+rec("other", "warning")+"'")
	}
	// Without validate's error (S-99 removed), warnings alone pass.
	code, _, stderr := checkRun(t, func(dir string) { setup(dir); clean(t); gate(t, "[]") })
	if code != 0 {
		t.Errorf("exit %d, want 0: %s", code, stderr)
	}
	if code, _, _ = checkRun(t, func(dir string) { setup(dir); clean(t); gate(t, "[]") }, "--strict"); code != 1 {
		t.Errorf("--strict: exit %d", code)
	}
	code, out, _ := checkRun(t, func(dir string) {
		setup(dir)
		clean(t)
		gate(t, "[warns, missing]")
	})
	if code != 1 || strings.Contains(out, "other/x") || !strings.Contains(out, `"rule":"check/checkerMissing"`) {
		t.Errorf("x-check.checkers: exit %d\n%s", code, out)
	}
}

// The complete stock gate is the default: removing a stock checker is an
// error, not a silent skip.
func TestStockGateRequiresFour(t *testing.T) {
	code, out, _ := checkRun(t, func(string) {})
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	for _, name := range stock {
		want := `"message":"the complete stock gate needs ` + name + `,`
		if !strings.Contains(out, want) {
			t.Errorf("no checkerMissing for %s (want %s) in\n%s", name, want, out)
		}
	}
}

// A checker that report can see but cannot run as it asks is an error, not a
// missing name and not a silent skip.
func TestIncompatibleExpected(t *testing.T) {
	code, out, _ := checkRun(t, func(dir string) {
		fake(t, dir, "future", `{"schema_versions":{"problem":{"min":9,"max":9}}}`, "echo '"+rec("future", "error")+"'")
		gate(t, "[future]")
	})
	if code != 1 || !strings.Contains(out, `"rule":"check/checkerIncompatible"`) || !strings.Contains(out, "future") {
		t.Errorf("exit %d, want an incompatible error:\n%s", code, out)
	}
	if strings.Contains(out, "future/x") {
		t.Error("ran an incompatible checker")
	}
}

// --only is the expected set for a run, so it does not also require the stock
// checkers.
func TestOnlyReplacesExpected(t *testing.T) {
	code, out, stderr := checkRun(t, func(dir string) {
		clean(t)
		fake(t, dir, "warns", "", "echo '"+rec("warns", "warning")+"'")
	}, "--only", "warns")
	if code != 0 || strings.Contains(out, "check/checkerMissing") || !strings.Contains(out, rec("warns", "warning")) {
		t.Errorf("exit %d, want only warns: %s\n%s", code, out, stderr)
	}
}

// A named checker that exits 1 without a problem record is a warning by
// default and a failure under --strict.
func TestExitOneWithNoProblems(t *testing.T) {
	code, out, _ := checkRun(t, func(dir string) {
		clean(t)
		fake(t, dir, "silent", "", "exit 1")
		gate(t, "[silent]")
	})
	if code != 0 || !strings.Contains(out, `"rule":"check/noProblems","level":"warning"`) {
		t.Errorf("exit %d, want a warning:\n%s", code, out)
	}
	if code, _, _ = checkRun(t, func(dir string) {
		clean(t)
		fake(t, dir, "silent", "", "exit 1")
		gate(t, "[silent]")
	}, "--strict"); code != 1 {
		t.Errorf("--strict: exit %d, want 1", code)
	}
}

// Exit 1 with a problem record is the checker doing its job, not the silent
// failure.
func TestExitOneWithProblems(t *testing.T) {
	code, out, _ := checkRun(t, func(dir string) {
		clean(t)
		fake(t, dir, "noisy", "", "echo '"+rec("noisy", "warning")+"'; exit 1")
		gate(t, "[noisy]")
	})
	if code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	if strings.Contains(out, "check/noProblems") || !strings.Contains(out, rec("noisy", "warning")) {
		t.Errorf("noisy checker:\n%s", out)
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{{"--only", "nope"}, {"--timeout", "soon"}, {"--bogus"}} {
		if code, _, stderr := checkRun(t, func(string) {}, args...); code != 2 {
			t.Errorf("%v: exit %d: %s", args, code, stderr)
		}
	}
}

func TestSourceMasksSecrets(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.md"), []byte("x\nkey = abcdef123456 end\nno cols\n"), 0o644)
	jobs := []*job{{stdout: []byte(`{"kind":"problem","path":"a.md","line":2,"column":7,"end_column":18,"rule":"secrets/k","level":"error","message":"m"}` + "\n" +
		`{"kind":"problem","path":"a.md","line":3,"rule":"secrets/k","level":"error","message":"m"}` + "\n")}}
	src := source(root, jobs)
	if l, ok := src("a.md", 2); !ok || l != "key = ************ end" {
		t.Errorf("%q", l)
	}
	if _, ok := src("a.md", 3); ok {
		t.Error("a secret line with no columns shown")
	}
	if l, _ := src("a.md", 1); l != "x" {
		t.Errorf("%q", l)
	}
}
