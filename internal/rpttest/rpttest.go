// Package rpttest gives tests the pinned rpt and a scratch copy of the
// fixture report.
package rpttest

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/astr4liteEx/themis/backend"
)

// RepoRoot is the rpt-plugins checkout.
func RepoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// Rpt finds an rpt that writes record schema 3 and reads format 2: $RPT_BIN,
// then .cache/bin/rpt (scripts/check.sh installs the pin there), then PATH.
// It sets RPT_BIN so sdk.Call uses it, and skips the test when there is
// none (fails it under CI=true).
func Rpt(t testing.TB) string {
	t.Helper()
	var tried []string
	for _, c := range []string{os.Getenv("RPT_BIN"), filepath.Join(RepoRoot(), ".cache", "bin", "rpt"), "rpt"} {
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
			t.Setenv("RPT_BIN", path)
			return path
		}
		tried = append(tried, path)
	}
	msg := "no rpt advertising report schema 3 and format 2 found (run scripts/check.sh, or set RPT_BIN); tried %v"
	if os.Getenv("CI") == "true" {
		t.Fatalf(msg, tried)
	}
	t.Skipf(msg, tried)
	return ""
}

// Report copies testdata/report into a temp folder, changes into it, and
// returns its path. RPT_REPORT_DIR is unset, so rpt finds it by walking up.
func Report(t testing.TB) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "report")
	if err := os.CopyFS(dst, os.DirFS(filepath.Join(RepoRoot(), "testdata", "report"))); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RPT_REPORT_DIR", "")
	os.Unsetenv("RPT_REPORT_DIR")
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
