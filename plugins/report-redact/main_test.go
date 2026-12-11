package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io/fs"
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

// A warning problem in an assembled stream is passed through untouched, not
// treated as the report record. A hand pipeline may put it before the report.
func TestWarningProblemsPassThrough(t *testing.T) {
	report := reporttest.ReportBin(t)
	reporttest.Backend(t, leaks.Backend)
	root := reporttest.Report(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cmd := exec.Command(report, "assemble")
	cmd.Dir = root
	in, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	warning := `{"kind":"problem","path":"-","rule":"conformance","level":"warning","message":"assembly warning","command":"assemble"}`
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), description(), []string{"--out", t.TempDir()},
		bytes.NewReader(append([]byte(warning+"\n"), in...)), &stdout, &stderr)
	if code != 0 || !strings.HasPrefix(stdout.String(), warning+"\n") || !strings.Contains(stdout.String(), `"kind":"report"`) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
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

// oldMasked plants a previous masked export and a file the run must keep.
func oldMasked(t *testing.T) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "redacted")
	if err := os.MkdirAll(filepath.Join(out, "findings", "evidence"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"findings/evidence/a.txt": "old a",
		"findings/evidence/b.txt": "old b",
		"keep.txt":                "keep me",
	} {
		if err := os.WriteFile(filepath.Join(out, filepath.FromSlash(name)), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func maskedFiles() []maskedFile {
	return []maskedFile{
		{path: "findings/evidence/a.txt", data: []byte("new a")},
		{path: "findings/evidence/b.txt", data: []byte("new b")},
	}
}

func maskedOutput(t *testing.T, out string) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, name := range []string{"findings/evidence/a.txt", "findings/evidence/b.txt", "keep.txt"} {
		b, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(name)))
		if err == nil {
			got[name] = string(b)
		} else if !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	return got
}

func noTemporaryOutput(t *testing.T, out string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(out), "."+filepath.Base(out)+".*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range matches {
		t.Errorf("left behind: %s", m)
	}
}

func sameMasked(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range b {
		if a[k] != v {
			return false
		}
	}
	return true
}

// A write failure while staging leaves a non-empty --out exactly as it was:
// no partial masked file, and the files a run didn't touch stay.
func TestWriteMaskedFailureLeavesTheOldOutput(t *testing.T) {
	out := oldMasked(t)
	defer func(old func(string, []byte, fs.FileMode) error) { writeFile = old }(writeFile)
	writeFile = func(name string, data []byte, perm fs.FileMode) error {
		if strings.HasSuffix(name, "b.txt") {
			return errors.New("no space left")
		}
		return os.WriteFile(name, data, perm)
	}
	if err := writeMasked(out, maskedFiles()); err == nil || !strings.Contains(err.Error(), "no space left") {
		t.Fatalf("got %v", err)
	}
	want := map[string]string{
		"findings/evidence/a.txt": "old a",
		"findings/evidence/b.txt": "old b",
		"keep.txt":                "keep me",
	}
	if got := maskedOutput(t, out); !sameMasked(got, want) {
		t.Errorf("old output changed: %v", got)
	}
	noTemporaryOutput(t, out)
}

// A rename failure after some masked files were moved in puts the old ones
// back and leaves no partial new output.
func TestWriteMaskedRenameFailureRestoresTheOldOutput(t *testing.T) {
	out := oldMasked(t)
	defer func(old func(string, string) error) { renameFile = old }(renameFile)
	failed := false
	renameFile = func(from, to string) error {
		if !failed && strings.HasSuffix(to, filepath.Join("redacted", "findings", "evidence", "b.txt")) {
			failed = true
			return errors.New("busy")
		}
		return os.Rename(from, to)
	}
	if err := writeMasked(out, maskedFiles()); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("got %v", err)
	}
	want := map[string]string{
		"findings/evidence/a.txt": "old a",
		"findings/evidence/b.txt": "old b",
		"keep.txt":                "keep me",
	}
	if got := maskedOutput(t, out); !sameMasked(got, want) {
		t.Errorf("old output changed: %v", got)
	}
	noTemporaryOutput(t, out)
}

// A successful run replaces only the changed evidence and keeps other files.
func TestWriteMaskedReplacesOnlyItsFiles(t *testing.T) {
	out := oldMasked(t)
	if err := writeMasked(out, maskedFiles()); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"findings/evidence/a.txt": "new a",
		"findings/evidence/b.txt": "new b",
		"keep.txt":                "keep me",
	}
	if got := maskedOutput(t, out); !sameMasked(got, want) {
		t.Errorf("got %v", got)
	}
	noTemporaryOutput(t, out)
}

// A new --out is created complete in one move, with its folders.
func TestWriteMaskedCreatesANewOut(t *testing.T) {
	out := filepath.Join(t.TempDir(), "redacted")
	if err := writeMasked(out, maskedFiles()); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"findings/evidence/a.txt": "new a",
		"findings/evidence/b.txt": "new b",
	}
	if got := maskedOutput(t, out); !sameMasked(got, want) {
		t.Errorf("got %v", got)
	}
}

// A non-empty --out keeps files the run didn't write and replaces the masked
// evidence only after the new copy is ready.
func TestOutReplacesMaskedEvidenceInPlace(t *testing.T) {
	out := filepath.Join(t.TempDir(), "redacted")
	old := filepath.Join(out, "findings", "evidence", "F-006-capture.txt")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("old copy"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "keep.txt"), []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, stderr, _ := redactRun(t, "", "--out", out)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	b, err := os.ReadFile(old)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) == "old copy" || !strings.Contains(string(b), "[REDACTED:") {
		t.Errorf("masked copy not replaced: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "keep.txt")); string(b) != "keep me" {
		t.Error("a file the run didn't write changed")
	}
}
