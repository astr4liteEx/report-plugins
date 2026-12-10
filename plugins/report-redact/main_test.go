package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astr4liteEx/prosecheck/redact"
	leaks "github.com/astr4liteEx/prosecheck/secrets"

	"github.com/astr4liteEx/report-plugins/internal/reporttest"
)

// redactRun assembles a fixture copy, with report.yaml's extra lines, and runs
// report-redact on it there.
func redactRun(t *testing.T, extra string, args ...string) (int, string, string, string) {
	t.Helper()
	report := reporttest.ReportBin(t)
	reporttest.Backend(t, leaks.Backend)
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
	cmd := exec.Command(report, "assemble")
	cmd.Dir = root
	in, _ := cmd.Output()
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), description(), args, bytes.NewReader(in), &stdout, &stderr)
	return code, stdout.String(), stderr.String(), root
}

func TestTermsSetting(t *testing.T) {
	code, out, stderr, _ := redactRun(t, "x-redact:\n  terms: [Acme, {term: web01, label: SERVER}]\n", "--out", t.TempDir())
	if code != 0 || !strings.Contains(out, "sso.[CLIENT]-SERVER.[CLIENT].local") || strings.Contains(strings.ToLower(out), "acme") {
		t.Errorf("exit %d: %s", code, stderr)
	}
}

func TestOutInsideReport(t *testing.T) {
	code, _, stderr, root := redactRun(t, "", "--out", "redacted")
	if code != 2 || !strings.Contains(stderr, "is inside the report") {
		t.Errorf("exit %d: %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(root, "redacted")); err == nil {
		t.Error("wrote into the report")
	}
}

func TestTermEntry(t *testing.T) {
	var ts []term
	if err := json.Unmarshal([]byte(`["Acme",{"term":"web01","label":"SERVER"}]`), &ts); err != nil || len(ts) != 2 ||
		redact.Term(ts[0]) != (redact.Term{Term: "Acme"}) || redact.Term(ts[1]) != (redact.Term{Term: "web01", Label: "SERVER"}) {
		t.Errorf("%+v %v", ts, err)
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{{"--out"}, {"--bogus"}, {"F-001"}} {
		if _, err := parse(args); err == nil {
			t.Errorf("%v parsed", args)
		}
	}
	if f, err := parse([]string{"--out=x", "--hosts", "--terms", "t", "--drop-images", "--dry-run"}); err != nil || f.out != "x" || f.terms != "t" || !f.hosts || !f.dropImages || !f.dryRun {
		t.Errorf("%+v %v", f, err)
	}
}
