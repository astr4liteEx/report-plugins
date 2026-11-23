package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astr4liteEx/rpt/sdk"
	"go.yaml.in/yaml/v3"

	"github.com/astr4liteEx/rpt-plugins/internal/rpttest"
	"github.com/astr4liteEx/rpt-plugins/internal/settings"
)

// The shipped style is warnings only (a team's style may block; ours
// doesn't), every rule parses, and none checks spelling (rpt-spag does).
func TestShippedStyle(t *testing.T) {
	rules, _ := fs.Glob(shipped, "styles/rpt/*.yml")
	if len(rules) < 5 {
		t.Fatalf("rules: %v", rules)
	}
	for _, r := range rules {
		b, _ := fs.ReadFile(shipped, r)
		var rule struct {
			Extends string `yaml:"extends"`
			Level   string `yaml:"level"`
			Message string `yaml:"message"`
		}
		if err := yaml.Unmarshal(b, &rule); err != nil {
			t.Errorf("%s: %v", r, err)
			continue
		}
		if rule.Level != "warning" || rule.Message == "" || rule.Extends == "" || rule.Extends == "spelling" {
			t.Errorf("%s: %+v", r, rule)
		}
	}
}

func TestValeINI(t *testing.T) {
	c := config{Checker: settings.Checker{Disable: []string{"style/rpt.Terms", "rpt.SQLi", "Acme.Tone"}, Enable: []string{"rpt.SQLi", "Acme.Passive"}}}
	got := valeINI([]string{"rpt", "Acme"}, "warning", c)
	for _, want := range []string{
		"StylesPath = styles\n",
		"MinAlertLevel = warning\n",
		"IgnoredScopes = ~text.frontmatter.title, code, tt\n\n[*.md]\n",
		"BasedOnStyles = rpt, Acme\n",
		"Acme.Passive = YES\nAcme.Tone = NO\nrpt.SQLi = YES\nrpt.Terms = NO\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("ini lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "rpt.SQLi = NO") {
		t.Errorf("enable didn't win:\n%s", got)
	}
}

func TestUnknownRules(t *testing.T) {
	rules := map[string][]string{"rpt": {"rpt.Terms", "rpt.SQLi"}}
	if key, bad := unknownRules(config{Checker: settings.Checker{Disable: []string{"rpt.Terms", "style/rpt.Term"}}}, rules); key != "disable" || strings.Join(bad, ",") != "rpt.Term" {
		t.Errorf("%s %v", key, bad)
	}
	if key, bad := unknownRules(config{Checker: settings.Checker{Enable: []string{"Acme.Tone"}}}, rules); key != "enable" || len(bad) != 1 {
		t.Errorf("%s %v", key, bad)
	}
	if _, bad := unknownRules(config{Checker: settings.Checker{Disable: []string{"style/rpt.SQLi"}}}, rules); bad != nil {
		t.Errorf("full name rejected: %v", bad)
	}
}

func TestValeFailure(t *testing.T) {
	got := valeFailure([]byte(`{"Line":6,"Path":".vale.ini","Text":"Style 'Acme' isn't on the StylesPath.","Code":"E201","Span":22}`))
	if got != "E201 Style 'Acme' isn't on the StylesPath." {
		t.Errorf("%q", got)
	}
}

// style runs rpt-style in a fixture copy with rpt.yaml's extra lines, and
// a user styles folder holding Acme.
func style(t *testing.T, extra string, args ...string) (int, []sdk.Problem, string) {
	t.Helper()
	rpttest.Rpt(t)
	rpttest.Backend(t, "vale")
	root := rpttest.Report(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	acme := filepath.Join(userStyles(), "Acme")
	os.MkdirAll(acme, 0o755)
	os.WriteFile(filepath.Join(acme, "Client.yml"), []byte("extends: existence\nmessage: \"Call the client 'Acme Corp', not '%s'.\"\nlevel: error\nignorecase: true\ntokens:\n  - the client\n"), 0o644)
	os.WriteFile(filepath.Join(acme, "Soft.yml"), []byte("extends: existence\nmessage: \"Consider '%s'.\"\nlevel: suggestion\ntokens:\n  - login\n"), 0o644)
	if extra != "" {
		f, err := os.OpenFile(filepath.Join(root, "rpt.yaml"), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(extra)
		f.Close()
	}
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

func count(ps []sdk.Problem, rule string) int {
	n := 0
	for _, p := range ps {
		if p.Rule == rule {
			n++
		}
	}
	return n
}

func TestTeamStyle(t *testing.T) {
	code, ps, stderr := style(t, "x-style:\n  styles: [rpt, Acme]\n")
	if code != 1 || count(ps, "style/Acme.Client") != 1 || count(ps, "style/rpt.Products") == 0 {
		t.Errorf("exit %d, problems %d Acme.Client, %d rpt.Products: %s", code, count(ps, "style/Acme.Client"), count(ps, "style/rpt.Products"), stderr)
	}
	for _, p := range ps {
		if p.Rule == "style/Acme.Client" && p.Level != sdk.Error {
			t.Errorf("Vale's error level didn't carry over: %+v", p)
		}
	}
	if count(ps, "style/Acme.Soft") != 0 {
		t.Errorf("a suggestion showed without --all")
	}
	_, ps, _ = style(t, "x-style:\n  styles: [rpt, Acme]\n", "--all")
	if count(ps, "style/Acme.Soft") == 0 {
		t.Errorf("--all didn't show suggestions")
	}
}

func TestStylesListReplacesRpt(t *testing.T) {
	_, ps, _ := style(t, "x-style:\n  styles: [Acme]\n")
	for _, p := range ps {
		if strings.HasPrefix(p.Rule, "style/rpt.") {
			t.Errorf("rpt style ran though styles leaves it out: %+v", p)
		}
	}
}

func TestStyleSettings(t *testing.T) {
	code, ps, stderr := style(t, `x-style:
  disable: [rpt.Terms]
  ignore:
    - {rule: rpt.Products, finding: F-005, text: Javascript}
    - {rule: rpt.Absolutes, finding: F-001}
rules:
  style/rpt.Headings: error
`)
	if code != 1 || count(ps, "style/rpt.Terms") != 0 || count(ps, "style/rpt.Products") != 3 || count(ps, "style/unusedIgnore") != 1 {
		t.Errorf("exit %d: Terms %d, Products %d, unusedIgnore %d", code, count(ps, "style/rpt.Terms"), count(ps, "style/rpt.Products"), count(ps, "style/unusedIgnore"))
	}
	if !strings.Contains(stderr, "rpt-style: 1 problem ignored, 1 rule disabled by rpt.yaml") {
		t.Errorf("notice: %s", stderr)
	}
}

func TestStyleBadSettings(t *testing.T) {
	for extra, want := range map[string]string{
		"x-style:\n  styles: [rpt, Nope]\n": "rpt.yaml: x-style.styles.1: no style Nope in ",
		"x-style:\n  disable: [rpt.Term]\n": "rpt.yaml: x-style.disable: not a rule of the styles in use: rpt.Term",
	} {
		code, _, stderr := style(t, extra)
		if code != 3 || !strings.Contains(stderr, want) {
			t.Errorf("%q: exit %d: %s", extra, code, stderr)
		}
	}
}

func TestUserRptStyleIgnored(t *testing.T) {
	rpttest.Rpt(t)
	rpttest.Backend(t, "vale")
	rpttest.Report(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	os.MkdirAll(filepath.Join(userStyles(), "rpt"), 0o755)
	os.WriteFile(filepath.Join(userStyles(), "rpt", "Products.yml"), []byte("extends: existence\nmessage: x\nlevel: error\ntokens: [the]\n"), 0o644)
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), description(), nil, &stdout, &stderr)
	if code != 0 || !strings.Contains(stderr.String(), "rpt is the shipped style") {
		t.Errorf("exit %d: %s", code, stderr.String())
	}
}

// A multi-byte character before the match: Vale counts code points.
func TestColumnsAreBytes(t *testing.T) {
	_, _, _ = style(t, "")
	page := filepath.Join("pages", "P-001-executive-summary.md")
	b, _ := os.ReadFile(page)
	b = bytes.Replace(b, []byte("and the design is very unique"), []byte("and the café design is very unique"), 1)
	os.WriteFile(page, b, 0o644)
	var stdout, stderr bytes.Buffer
	run(context.Background(), description(), []string{"P-001"}, &stdout, &stderr)
	line := strings.Split(string(b), "\n")[6]
	col := strings.Index(line, "very unique") + 1
	want := `"line":7,"column":` + itoa(col) + `,"rule":"style/rpt.Absolutes"`
	if !strings.Contains(stdout.String(), want) || !strings.Contains(stdout.String(), `"end_column":`+itoa(col+len("very unique")-1)) {
		t.Errorf("want %s:\n%s", want, stdout.String())
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
