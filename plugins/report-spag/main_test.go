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

	"github.com/astr4liteEx/report-plugins/internal/problems"
	"github.com/astr4liteEx/report-plugins/internal/reporttest"
)

func TestParseFlags(t *testing.T) {
	f, err := parseFlags([]string{"F-001", "--dialect", "us", "--word=nmap", "--word", "ffuf", "--words", "w.txt", "--strict", "P-001"})
	if err != nil || f.dialect != "us" || strings.Join(f.words, ",") != "nmap,ffuf" || f.wordFiles[0] != "w.txt" || !f.strict || strings.Join(f.ids, ",") != "F-001,P-001" {
		t.Errorf("%+v %v", f, err)
	}
	for _, bad := range [][]string{{"--dialect", "fr"}, {"--word"}, {"--fix"}} {
		if _, err := parseFlags(bad); err == nil {
			t.Errorf("%v parsed", bad)
		}
	}
}

// spag runs report-spag in a fixture copy with report.yaml's extra lines.
func spag(t *testing.T, extra string, args ...string) (int, []sdk.Problem, string) {
	t.Helper()
	reporttest.ReportBin(t)
	reporttest.Backend(t, "harper-cli")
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

func where(ps []sdk.Problem) string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Rule+"@"+strings.TrimPrefix(problems.Where(p), filepath.Dir(p.Path)+"/")+":"+string(p.Level))
	}
	return strings.Join(out, " ")
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestSpagSettings(t *testing.T) {
	code, ps, stderr := spag(t, `x-spag:
  words: [screan]
  enable: [UseTitleCase]
  ignore:
    - {rule: SpellCheck, finding: F-004, text: pasword}
    - {rule: VeryUnique, finding: F-001}
rules:
  spag/SpellCheck: error
`)
	got := where(ps)
	if code != 1 {
		t.Errorf("exit %d, want 1 (an error-level rule): %s", code, stderr)
	}
	if strings.Contains(got, "weak-password.md") && strings.Contains(got, "SpellCheck@weak") {
		t.Errorf("ignored or allowed words reported: %s", got)
	}
	for _, want := range []string{"spag/SpellCheck@P-001-executive-summary.md:6:54:error", "spag/unusedIgnore", "spag/UseTitleCase"} {
		if !strings.Contains(got, want) {
			t.Errorf("problems %s lack %s", got, want)
		}
	}
	if !strings.Contains(stderr, "report-spag: 2 problems ignored by report.yaml") {
		t.Errorf("no suppression notice: %s", stderr)
	}
}

func TestSpagDisableUnknownRule(t *testing.T) {
	code, _, stderr := spag(t, "x-spag:\n  disable: [SpelCheck]\n")
	if code != 3 || !strings.Contains(stderr, "report.yaml: x-spag.disable: Harper has no rule SpelCheck") {
		t.Errorf("exit %d: %s", code, stderr)
	}
}

func TestSpagWordsFile(t *testing.T) {
	list := filepath.Join(t.TempDir(), "words.txt")
	os.WriteFile(list, []byte("pasword\nscrean\n"), 0o644)
	code, ps, stderr := spag(t, "", "--words", list, "F-004")
	if code != 0 || len(ps) != 0 {
		t.Errorf("exit %d, problems %s: %s", code, where(ps), stderr)
	}
}

func TestSpagCRLFAndUnicode(t *testing.T) {
	reporttest.ReportBin(t)
	_, _, _ = spag(t, "")
	// spag left us in the fixture copy: rewrite the page with CRLF and a
	// multi-byte character before the typo.
	page := filepath.Join("pages", "P-001-executive-summary.md")
	b, _ := os.ReadFile(page)
	b = bytes.ReplaceAll(b, []byte("Users recieve"), []byte("Café users recieve"))
	b = bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n"))
	os.WriteFile(page, b, 0o644)
	var stdout, stderr bytes.Buffer
	run(context.Background(), description(), []string{"P-001"}, &stdout, &stderr)
	line := strings.Split(string(b), "\r\n")[5]
	want := strings.Index(line, "recieve") + 1
	if !strings.Contains(stdout.String(), `"line":6,"column":`+itoa(want)+`,`) {
		t.Errorf("recieve isn't at 6:%d:\n%s%s", want, stdout.String(), stderr.String())
	}
}
