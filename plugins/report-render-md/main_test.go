package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astr4liteEx/prosecheck/doc"
	"github.com/astr4liteEx/prosecheck/lint"
	"github.com/astr4liteEx/report/sdk"

	"github.com/astr4liteEx/report-plugins/internal/reporttest"
)

// assemble is report assemble on a fixture copy, after edit.
func assemble(t *testing.T, edit func(root string)) []byte {
	t.Helper()
	report := reporttest.ReportBin(t)
	root := reporttest.Report(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if edit != nil {
		edit(root)
	}
	cmd := exec.Command(report, "assemble")
	cmd.Dir = root
	in, _ := cmd.Output()
	return in
}

// renderRun renders a fixture copy, after edit.
func renderRun(t *testing.T, edit func(root string), args ...string) (int, string, string) {
	t.Helper()
	in := assemble(t, edit)
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), description(), args, bytes.NewReader(in), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// The layout is lint clean: report-lint's rules find nothing in report.md
// but what the fixture plants in its content (a "click here" link).
func TestLintClean(t *testing.T) {
	b := reporttest.Backend(t, lint.Backend)
	out := filepath.Join(t.TempDir(), "out")
	if code, _, stderr := renderRun(t, nil, "--out", out, "--title", "Test", "--client", "Acme", "--author", "Me"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	d, err := doc.Read(filepath.Join(out, "report.md"))
	if err != nil {
		t.Fatal(err)
	}
	ps, err := lint.Check(context.Background(), b, []*doc.Doc{d}, lint.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.Rule != "MD059" {
			t.Errorf("%s:%d %s %s", p.Path, p.Line, p.Rule, p.Message)
		}
	}
}

func TestRefusals(t *testing.T) {
	if code, _, stderr := renderRun(t, nil); code != 2 || !strings.Contains(stderr, "--out is required") {
		t.Errorf("no --out: exit %d %s", code, stderr)
	}
	code, _, stderr := renderRun(t, nil, "--out", "share")
	if code != 2 || !strings.Contains(stderr, "inside the report") {
		t.Errorf("inside: exit %d %s", code, stderr)
	}
	full := t.TempDir()
	os.WriteFile(filepath.Join(full, "notes.txt"), []byte("mine"), 0o644)
	if code, _, stderr = renderRun(t, nil, "--out", full); code != 2 || !strings.Contains(stderr, "isn't empty") {
		t.Errorf("non-empty: exit %d %s", code, stderr)
	}
	if code, _, stderr = renderRun(t, nil, "--out", full, "--force"); code != 0 {
		t.Errorf("--force: exit %d %s", code, stderr)
	}
	if b, _ := os.ReadFile(filepath.Join(full, "notes.txt")); string(b) != "mine" {
		t.Error("--force removed a file it didn't write")
	}
}

// An error problem on stdin: each upstream problem is passed on, nothing is
// written, and the exit code is 1.
func TestStopsAtError(t *testing.T) {
	in := assemble(t, nil)
	planted := `{"kind":"problem","path":"x","rule":"r","level":"error","message":"m","command":"validate"}`
	out := filepath.Join(t.TempDir(), "out")
	var o, e bytes.Buffer
	code := run(context.Background(), description(), []string{"--out", out}, strings.NewReader(planted+"\n"+string(in)), &o, &e)
	if code != 1 || !strings.HasPrefix(o.String(), planted+"\n") || strings.Count(o.String(), `"kind":"problem"`) < 2 {
		t.Errorf("exit %d %q", code, o.String())
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("wrote --out despite the error")
	}
}

// It reads problem records to find upstream errors, so problem is part of
// its declared input, not an undeclared accident.
func TestDescribeRequiresProblemKind(t *testing.T) {
	d := description()
	if d.Requires == nil {
		t.Fatal("no requires")
	}
	r, ok := d.Requires.SchemaVersions[sdk.KindProblem]
	if !ok || r.Min != 1 || r.Max != 1 {
		t.Errorf("problem requires %+v, present %v", r, ok)
	}
}

// assemble may follow its report record with warning problems, and a hand
// pipeline may put one before it. A renderer reads every record, takes the
// report wherever it is, passes the warnings on, and never treats one as the
// report record.
func TestWarningProblemsAreTolerated(t *testing.T) {
	in := assemble(t, nil)
	warning := `{"kind":"problem","path":"-","rule":"conformance","level":"warning","message":"assembly warning","command":"assemble"}`
	for _, tc := range []struct{ name, stream string }{
		{"before", warning + "\n" + string(in)},
		{"after", string(in) + warning + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "out")
			var o, e bytes.Buffer
			code := run(context.Background(), description(), []string{"--out", out}, strings.NewReader(tc.stream), &o, &e)
			if code != 0 || !strings.Contains(o.String(), warning) {
				t.Errorf("exit %d, stdout %q, stderr %q", code, o.String(), e.String())
			}
			if _, err := os.Stat(filepath.Join(out, "report.md")); err != nil {
				t.Errorf("no report.md: %v", err)
			}
		})
	}
}

// Every malformed line is reported, not only the first, and nothing is
// rendered.
func TestReportsEveryMalformedLine(t *testing.T) {
	reporttest.Report(t)
	out := filepath.Join(t.TempDir(), "out")
	var o, e bytes.Buffer
	code := run(context.Background(), description(), []string{"--out", out}, strings.NewReader("not json\n{}\nworse\n"), &o, &e)
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	for _, line := range []string{`"line":1`, `"line":3`} {
		if !strings.Contains(o.String(), line) {
			t.Errorf("no %s in %q", line, o.String())
		}
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("wrote --out despite malformed input")
	}
}

func TestMissingEvidence(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	code, _, stderr := renderRun(t, func(root string) {
		os.Remove(filepath.Join(root, "findings/evidence/F-003-login.png"))
	}, "--out", out)
	if code != 0 || !strings.Contains(stderr, "skipped findings/evidence/F-003-login.png: the file is missing") {
		t.Errorf("exit %d %s", code, stderr)
	}
}

func TestBody(t *testing.T) {
	in := "# Top\n\ntext   \nmore \n\n```sh\n# comment   \n```\n\n#nospace\n"
	want := "### Top\n\ntext  \nmore\n\n```sh\n# comment   \n```\n\n#nospace"
	if got := body(in, 2); got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	if cell("a|b\nc") != `a\|b c` {
		t.Error("cell")
	}
	if got := targets([]sdk.Target{{Scope: "S-1", Row: &sdk.ScopeRow{Host: "10.0.0.5", Port: 443}}, {Scope: "S-2", Host: "10.0.1.7", Row: &sdk.ScopeRow{Host: "10.0.1.0/24"}, Protocol: "udp"}}); got != "10.0.0.5:443, 10.0.1.7/udp" {
		t.Errorf("targets %q", got)
	}
}

// oldExport plants a previous export and a file --force must leave alone.
func oldExport(t *testing.T) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out")
	if err := os.MkdirAll(filepath.Join(out, "evidence"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"report.md":        "old report",
		"evidence/old.txt": "old evidence",
		"keep.txt":         "keep me",
	} {
		if err := os.WriteFile(filepath.Join(out, filepath.FromSlash(name)), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func exportFiles(t *testing.T, out string) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, name := range []string{"report.md", "evidence/old.txt", "keep.txt"} {
		b, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(name)))
		if err == nil {
			got[name] = string(b)
		} else if !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	return got
}

func noTemporaryExport(t *testing.T, out string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(out), "."+filepath.Base(out)+".*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range matches {
		t.Errorf("left behind: %s", m)
	}
}

// --force replaces a previous export only after the new one is complete: a
// write failure leaves the old report.md and evidence/ intact, and the
// destination keeps files it didn't write.
func TestForceWriteFailureLeavesTheOldExport(t *testing.T) {
	out := oldExport(t)
	defer func(old func(string, []byte, fs.FileMode) error) { writeFile = old }(writeFile)
	writeFile = func(name string, data []byte, perm fs.FileMode) error {
		if strings.HasSuffix(name, "report.md") {
			return errors.New("no space left")
		}
		return os.WriteFile(name, data, perm)
	}
	if err := write(flags{out: out, force: true}, "# new", nil); err == nil || !strings.Contains(err.Error(), "no space left") {
		t.Fatalf("got %v", err)
	}
	want := map[string]string{"report.md": "old report", "evidence/old.txt": "old evidence", "keep.txt": "keep me"}
	if got := exportFiles(t, out); !mapsEqual(got, want) {
		t.Errorf("old export changed: %v", got)
	}
	noTemporaryExport(t, out)
}

// A rename failure after the old export was moved aside puts it back.
func TestForceRenameFailureRestoresTheOldExport(t *testing.T) {
	out := oldExport(t)
	defer func(old func(string, string) error) { renameFile = old }(renameFile)
	failed := false
	renameFile = func(from, to string) error {
		if !failed && (strings.HasSuffix(to, filepath.Join("out", "report.md")) || strings.HasSuffix(to, filepath.Join("out", "evidence"))) {
			failed = true
			return errors.New("busy")
		}
		return os.Rename(from, to)
	}
	if err := write(flags{out: out, force: true}, "# new", nil); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("got %v", err)
	}
	want := map[string]string{"report.md": "old report", "evidence/old.txt": "old evidence", "keep.txt": "keep me"}
	if got := exportFiles(t, out); !mapsEqual(got, want) {
		t.Errorf("old export changed: %v", got)
	}
	noTemporaryExport(t, out)
}

// --force swaps report.md and evidence/, keeps other files, and leaves no
// temporary folder.
func TestForceReplacesTheExport(t *testing.T) {
	out := oldExport(t)
	if err := write(flags{out: out, force: true}, "# new", nil); err != nil {
		t.Fatal(err)
	}
	got := exportFiles(t, out)
	if got["report.md"] != "# new" || got["keep.txt"] != "keep me" {
		t.Errorf("got %v", got)
	}
	if _, ok := got["evidence/old.txt"]; ok {
		t.Error("old evidence survived")
	}
	noTemporaryExport(t, out)
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
