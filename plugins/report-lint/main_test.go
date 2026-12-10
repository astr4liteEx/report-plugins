package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astr4liteEx/report/sdk"

	"github.com/astr4liteEx/report-plugins/internal/reporttest"
)

// lintRun runs report-lint in a fixture copy with report.yaml's extra lines.
func lintRun(t *testing.T, extra string, args ...string) (int, []sdk.Problem, string) {
	t.Helper()
	reporttest.ReportBin(t)
	reporttest.Backend(t, "rumdl")
	root := reporttest.Report(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if extra != "" {
		f, err := os.OpenFile(filepath.Join(root, "report.yaml"), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(extra)
		f.Close()
	}
	// A messier page than the fixture's.
	page := filepath.Join(root, "pages", "P-001-executive-summary.md")
	b, _ := os.ReadFile(page)
	b = append(b, []byte("\nCafé <b>notes</b> at http://example.com, from burp.  \n")...)
	os.WriteFile(page, b, 0o644)

	var stdout, stderr bytes.Buffer
	code := run(context.Background(), description(), args, &stdout, &stderr)
	var ps []sdk.Problem
	for l := range bytes.Lines(stdout.Bytes()) {
		var p sdk.Problem
		if json.Unmarshal(l, &p) == nil && p.Kind == sdk.KindProblem {
			ps = append(ps, p)
		}
	}
	return code, ps, stderr.String()
}

func rules(ps []sdk.Problem) string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Rule+":"+string(p.Level))
	}
	return strings.Join(out, ",")
}

func TestLintFixture(t *testing.T) {
	code, ps, stderr := lintRun(t, "")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	got := rules(ps)
	for _, want := range []string{"lint/MD009:warning", "lint/MD033:warning", "lint/MD034:warning"} {
		if !strings.Contains(got, want) {
			t.Errorf("problems %s lack %s", got, want)
		}
	}
	for _, p := range ps {
		// rumdl counts characters: the URL is character 22, byte 23 ("é" is 2).
		if p.Rule == "lint/MD034" && (p.Column != 23 || p.Rev == "" || p.Path != "pages/P-001-executive-summary.md") {
			t.Errorf("MD034: %+v", p)
		}
	}
}

func TestLintSettings(t *testing.T) {
	code, ps, stderr := lintRun(t, `x-lint:
  disable: [MD034]
  strict: true
  ignore:
    - {rule: MD009, finding: P-001, text: "very unique"}
    - {rule: MD009, finding: F-001}
rules:
  lint/MD033: error
`)
	if code != 1 {
		t.Errorf("exit %d, want 1 (an error, and strict)", code)
	}
	got := rules(ps)
	if strings.Contains(got, "MD034") || strings.Contains(got, "MD009:warning") {
		t.Errorf("disabled or ignored problems kept: %s", got)
	}
	if !strings.Contains(got, "lint/MD033:error") || !strings.Contains(got, "lint/unusedIgnore:warning") {
		t.Errorf("problems: %s", got)
	}
	if !strings.Contains(stderr, "report-lint: 1 problem ignored, 1 rule disabled by report.yaml") {
		t.Errorf("no suppression notice: %s", stderr)
	}
}

func TestLintBadOption(t *testing.T) {
	code, _, stderr := lintRun(t, "x-lint:\n  options:\n    MD007: {indnet: 4}\n")
	if code != 3 || !strings.Contains(stderr, "report.yaml: x-lint.options.MD007.indnet") {
		t.Errorf("exit %d: %s", code, stderr)
	}
}

func TestLintOptionsReachRumdl(t *testing.T) {
	// MD044 checks nothing until names lists a spelling.
	if _, ps, _ := lintRun(t, ""); strings.Contains(rules(ps), "MD044") {
		t.Fatalf("MD044 fired without names: %s", rules(ps))
	}
	_, ps, stderr := lintRun(t, "x-lint:\n  options:\n    MD044: {names: [Burp]}\n")
	if !strings.Contains(rules(ps), "lint/MD044") {
		t.Errorf("options.MD044.names didn't reach rumdl: %s\n%s", rules(ps), stderr)
	}
}

func TestLintDiffChangesNothing(t *testing.T) {
	reporttest.ReportBin(t)
	code, _, stderr := lintRun(t, "", "--diff")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	before, _ := os.ReadFile(filepath.Join("pages", "P-001-executive-summary.md"))
	if !bytes.Contains(before, []byte("burp.  \n")) {
		t.Errorf("--diff changed the page")
	}
}
