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

// style runs report-style in a fixture copy with report.yaml's extra lines, and
// a user styles folder holding Acme.
func styleRun(t *testing.T, extra string, args ...string) (int, []sdk.Problem, string) {
	t.Helper()
	reporttest.ReportBin(t)
	reporttest.Backend(t, "vale")
	root := reporttest.Report(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	acme := filepath.Join(userStyles(), "Acme")
	os.MkdirAll(acme, 0o755)
	os.WriteFile(filepath.Join(acme, "Client.yml"), []byte("extends: existence\nmessage: \"Call the client 'Acme Corp', not '%s'.\"\nlevel: error\nignorecase: true\ntokens:\n  - the client\n"), 0o644)
	os.WriteFile(filepath.Join(acme, "Soft.yml"), []byte("extends: existence\nmessage: \"Consider '%s'.\"\nlevel: suggestion\ntokens:\n  - login\n"), 0o644)
	if extra != "" {
		f, err := os.OpenFile(filepath.Join(root, "report.yaml"), os.O_APPEND|os.O_WRONLY, 0)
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
	code, ps, stderr := styleRun(t, "x-style:\n  styles: [report, Acme]\n")
	if code != 1 || count(ps, "style/Acme.Client") != 1 || count(ps, "style/report.Products") == 0 {
		t.Errorf("exit %d, problems %d Acme.Client, %d report.Products: %s", code, count(ps, "style/Acme.Client"), count(ps, "style/report.Products"), stderr)
	}
	for _, p := range ps {
		if p.Rule == "style/Acme.Client" && p.Level != sdk.Error {
			t.Errorf("Vale's error level didn't carry over: %+v", p)
		}
	}
	if count(ps, "style/Acme.Soft") != 0 {
		t.Errorf("a suggestion showed without --all")
	}
	_, ps, _ = styleRun(t, "x-style:\n  styles: [report, Acme]\n", "--all")
	if count(ps, "style/Acme.Soft") == 0 {
		t.Errorf("--all didn't show suggestions")
	}
}

func TestStylesListReplacesRpt(t *testing.T) {
	_, ps, _ := styleRun(t, "x-style:\n  styles: [Acme]\n")
	for _, p := range ps {
		if strings.HasPrefix(p.Rule, "style/report.") {
			t.Errorf("report style ran though styles leaves it out: %+v", p)
		}
	}
}

func TestStyleSettings(t *testing.T) {
	code, ps, stderr := styleRun(t, `x-style:
  disable: [report.Terms]
  ignore:
    - {rule: report.Products, finding: F-005, text: Javascript}
    - {rule: report.Absolutes, finding: F-001}
rules:
  style/report.Headings: error
`)
	if code != 1 || count(ps, "style/report.Terms") != 0 || count(ps, "style/report.Products") != 3 || count(ps, "style/unusedIgnore") != 1 {
		t.Errorf("exit %d: Terms %d, Products %d, unusedIgnore %d", code, count(ps, "style/report.Terms"), count(ps, "style/report.Products"), count(ps, "style/unusedIgnore"))
	}
	if !strings.Contains(stderr, "report-style: 1 problem ignored, 1 rule disabled by report.yaml") {
		t.Errorf("notice: %s", stderr)
	}
}

func TestStyleBadSettings(t *testing.T) {
	for extra, want := range map[string]string{
		"x-style:\n  styles: [report, Nope]\n": "report.yaml: x-style.styles.1: no style Nope in ",
		"x-style:\n  disable: [report.Term]\n": "report.yaml: x-style.disable: not a rule of the styles in use: report.Term",
	} {
		code, _, stderr := styleRun(t, extra)
		if code != 3 || !strings.Contains(stderr, want) {
			t.Errorf("%q: exit %d: %s", extra, code, stderr)
		}
	}
}

func TestUserRptStyleIgnored(t *testing.T) {
	reporttest.ReportBin(t)
	reporttest.Backend(t, "vale")
	reporttest.Report(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	os.MkdirAll(filepath.Join(userStyles(), "report"), 0o755)
	os.WriteFile(filepath.Join(userStyles(), "report", "Products.yml"), []byte("extends: existence\nmessage: x\nlevel: error\ntokens: [the]\n"), 0o644)
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), description(), nil, &stdout, &stderr)
	if code != 0 || !strings.Contains(stderr.String(), "report is the shipped style") {
		t.Errorf("exit %d: %s", code, stderr.String())
	}
}

// A multi-byte character before the match: Vale counts code points.
func TestColumnsAreBytes(t *testing.T) {
	_, _, _ = styleRun(t, "")
	page := filepath.Join("pages", "P-001-executive-summary.md")
	b, _ := os.ReadFile(page)
	b = bytes.Replace(b, []byte("and the design is very unique"), []byte("and the café design is very unique"), 1)
	os.WriteFile(page, b, 0o644)
	var stdout, stderr bytes.Buffer
	run(context.Background(), description(), []string{"P-001"}, &stdout, &stderr)
	line := strings.Split(string(b), "\n")[6]
	col := strings.Index(line, "very unique") + 1
	want := `"line":7,"column":` + itoa(col) + `,"rule":"style/report.Absolutes"`
	if !strings.Contains(stdout.String(), want) || !strings.Contains(stdout.String(), `"end_column":`+itoa(col+len("very unique")-1)) {
		t.Errorf("want %s:\n%s", want, stdout.String())
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
