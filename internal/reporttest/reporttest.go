// Package reporttest gives tests the pinned report and a scratch copy of the
// fixture report.
package reporttest

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/astr4liteEx/prosecheck/backend"
)

// RepoRoot is the report-plugins checkout.
func RepoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// Report finds an report that writes record schema 3 and reads format 2: $REPORT_BIN,
// then .cache/bin/report (scripts/check.sh installs the pin there), then PATH.
// It sets REPORT_BIN so sdk.Call uses it, and skips the test when there is
// none (fails it under CI=true).
func ReportBin(t testing.TB) string {
	t.Helper()
	var tried []string
	for _, c := range []string{os.Getenv("REPORT_BIN"), filepath.Join(RepoRoot(), ".cache", "bin", "report"), "report"} {
		if c == "" {
			continue
		}
		path, err := exec.LookPath(c)
		if err != nil {
			continue
		}
		out, err := exec.Command(path, "version", "--json").Output()
		var v struct {
			SchemaVersions map[string]int `json:"schema_versions"`
			Format         int            `json:"format"`
		}
		if err == nil && json.Unmarshal(bytes.TrimSpace(out), &v) == nil && v.SchemaVersions["report"] == 3 && v.Format == 2 {
			t.Setenv("REPORT_BIN", path)
			return path
		}
		tried = append(tried, path)
	}
	msg := "no report advertising report schema 3 and format 2 found (run scripts/check.sh, or set REPORT_BIN); tried %v"
	if os.Getenv("CI") == "true" {
		t.Fatalf(msg, tried)
	}
	t.Skipf(msg, tried)
	return ""
}

// Report copies testdata/report into a temp folder, changes into it, and
// returns its path. REPORT_REPORT_DIR is unset, so report finds it by walking up.
func Report(t testing.TB) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "report")
	if err := os.CopyFS(dst, os.DirFS(filepath.Join(RepoRoot(), "testdata", "report"))); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REPORT_REPORT_DIR", "")
	os.Unsetenv("REPORT_REPORT_DIR")
	t.Chdir(dst)
	return dst
}

// Backend finds the pinned backend name as a plugin would, and skips the
// test when there is none (fails it under CI=true). Call it before changing
// XDG_DATA_HOME, which is where the private backends folder is.
func Backend(t testing.TB, name string) *backend.Backend {
	t.Helper()
	b, err := backend.Find(name)
	if err == nil {
		return b
	}
	if os.Getenv("CI") == "true" {
		t.Fatalf("%v", err)
	}
	t.Skipf("%v", err)
	return nil
}
