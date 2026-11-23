package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astr4liteEx/rpt/sdk"

	"github.com/astr4liteEx/rpt-plugins/internal/rpttest"
	"github.com/astr4liteEx/rpt-plugins/internal/settings"
)

func TestDisabledRules(t *testing.T) {
	c := config{Checker: settings.Checker{Disable: []string{"md033", "lint/MD034", "MD013"}, Enable: []string{"MD040", "lint/MD033"}}}
	got := strings.Join(disabledRules(c), ",")
	if got != "MD013,MD014,MD034,MD036,MD041,MD043" {
		t.Errorf("disabled = %s", got)
	}
}

func TestRumdlConfig(t *testing.T) {
	c := config{Options: map[string]map[string]any{
		"MD007": {"indent": 4.0},
		"MD044": {"names": []any{"rpt", "Burp Suite"}, "code-blocks": false, "odd key": 1.5},
		"MD003": {"style": `a"b`, "nested": map[string]any{"x": 1.0}},
	}}
	got, err := rumdlConfig(&settings.Loaded{Command: command}, c)
	if err != nil {
		t.Fatal(err)
	}
	want := `# Written by rpt-lint for one run.
[global]
disable = ["MD013", "MD014", "MD036", "MD040", "MD041", "MD043"]

[MD003]
nested = {x = 1}
style = "a\"b"

[MD007]
indent = 4

[MD044]
code-blocks = false
names = ["rpt", "Burp Suite"]
"odd key" = 1.5
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	_, err = rumdlConfig(&settings.Loaded{Command: command}, config{Options: map[string]map[string]any{"MD007": {"indent": nil}}})
	if u, ok := err.(*settings.Unusable); !ok || u.Key != "x-lint.options.MD007.indent" {
		t.Errorf("null option: %v", err)
	}
}

func TestConfigProblem(t *testing.T) {
	l := &settings.Loaded{Command: command}
	for stderr, key := range map[string]string{
		"[config warning] Unknown option for rule MD007: bogus\n":                               "x-lint.options.MD007.bogus",
		"[config warning] Type mismatch for MD007.indent: expected integer, got string\nmore\n": "x-lint.options.MD007.indent",
		"[config warning] Unknown rule in rumdl.toml: MD999 (did you mean: MD009?)\n":           "x-lint.options.MD999",
		"[config warning] Unknown rule in global.disable: MD999 (did you mean: MD009?)\n":       "x-lint.disable",
		"[config warning] Something new\n":                                                      "x-lint.options",
	} {
		u := configProblem(l, []byte(stderr))
		if u == nil || u.Key != key {
			t.Errorf("%q: %+v, want key %s", stderr, u, key)
		}
	}
	if u := configProblem(l, []byte("Success: No issues found\n")); u != nil {
		t.Errorf("no warning: %+v", u)
	}
}

func TestDiffBlocks(t *testing.T) {
	out := "--- /r/a.md\n+++ /r/a.md\n@@ -1,2 +1,2 @@\n x\n-y \n+y\n \n/r/b.md:6:1: [MD033] Inline HTML found: <b>\n--- /r/b.md\n+++ /r/b.md\n@@ -1 +1 @@\n-<http\n+<http>\n\nIssues: Found 2\n"
	got := diffBlocks([]byte(out))
	if len(got) != 2 || strings.Join(got["/r/a.md"], "|") != "@@ -1,2 +1,2 @@| x|-y |+y| " || len(got["/r/b.md"]) != 3 {
		t.Errorf("blocks: %q", got)
	}
}

// lint runs rpt-lint in a fixture copy with rpt.yaml's extra lines.
func lint(t *testing.T, extra string, args ...string) (int, []sdk.Problem, string) {
	t.Helper()
	rpttest.Rpt(t)
	rpttest.Backend(t, "rumdl")
	root := rpttest.Report(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if extra != "" {
		f, err := os.OpenFile(filepath.Join(root, "rpt.yaml"), os.O_APPEND|os.O_WRONLY, 0)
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
	code, ps, stderr := lint(t, "")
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
	code, ps, stderr := lint(t, `x-lint:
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
	if !strings.Contains(stderr, "rpt-lint: 1 problem ignored, 1 rule disabled by rpt.yaml") {
		t.Errorf("no suppression notice: %s", stderr)
	}
}

func TestLintBadOption(t *testing.T) {
	code, _, stderr := lint(t, "x-lint:\n  options:\n    MD007: {indnet: 4}\n")
	if code != 3 || !strings.Contains(stderr, "rpt.yaml: x-lint.options.MD007.indnet") {
		t.Errorf("exit %d: %s", code, stderr)
	}
}

func TestLintOptionsReachRumdl(t *testing.T) {
	// MD044 checks nothing until names lists a spelling.
	if _, ps, _ := lint(t, ""); strings.Contains(rules(ps), "MD044") {
		t.Fatalf("MD044 fired without names: %s", rules(ps))
	}
	_, ps, stderr := lint(t, "x-lint:\n  options:\n    MD044: {names: [Burp]}\n")
	if !strings.Contains(rules(ps), "lint/MD044") {
		t.Errorf("options.MD044.names didn't reach rumdl: %s\n%s", rules(ps), stderr)
	}
}

func TestLintDiffChangesNothing(t *testing.T) {
	rpttest.Rpt(t)
	code, _, stderr := lint(t, "", "--diff")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	before, _ := os.ReadFile(filepath.Join("pages", "P-001-executive-summary.md"))
	if !bytes.Contains(before, []byte("burp.  \n")) {
		t.Errorf("--diff changed the page")
	}
}
