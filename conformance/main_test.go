package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/astr4liteEx/rpt-plugins/internal/rpttest"
)

// harness runs the harness over the test plugins and chains in testdata.
func harness(t *testing.T, args ...string) (string, int) {
	t.Helper()
	rpt := rpttest.Rpt(t)
	var out, errOut bytes.Buffer
	base := []string{"-root", rpttest.RepoRoot(), "-rpt", rpt,
		"-plugins", "conformance/testdata/plugins", "-expect", "conformance/testdata/expect", "-chains", "conformance/testdata/chains"}
	code := run(append(base, args...), &out, &errOut)
	if errOut.Len() > 0 {
		t.Logf("stderr: %s", errOut.String())
	}
	return out.String(), code
}

// The reference checker passes everything.
func TestReferenceCheckerPasses(t *testing.T) {
	out, code := harness(t, "-no-chains", "fakecheck")
	if code != 0 || !strings.HasPrefix(out, "ok   fakecheck:") || !strings.Contains(out, ", 0 failed, 0 skipped") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

// Each rule rpt-fakebad breaks is caught.
func TestBrokenCheckerFails(t *testing.T) {
	out, code := harness(t, "-no-chains", "fakebad")
	if code != 1 {
		t.Fatalf("exit %d, want 1:\n%s", code, out)
	}
	for _, want := range []string{
		"describe/usage", "describe/version", "describe/requires:", "describe/requires-closed",
		"usage/unknown-flag:", "run/fakebad/report-unchanged", "run/fakebad/golden", "run/fakebad/stderr",
		"checker/rule", "checker/path-relative", "checker/line", "checker/rev", "checker/exit", "checker/strict",
		"checker/by-id", "checker/terminal", "checker/broken-file-notice", "settings/schema", "isolation", "backend/missing",
	} {
		if !strings.Contains(out, "FAIL  "+want) {
			t.Errorf("didn't catch %s", want)
		}
	}
	if t.Failed() {
		t.Log(out)
	}
}

// The chains check holds a chain to what rpt-tui reads and runs its steps.
func TestChains(t *testing.T) {
	out, code := harness(t, "fakecheck")
	if code != 1 {
		t.Fatalf("exit %d, want 1:\n%s", code, out)
	}
	for _, want := range []string{
		"chains/check/name-free", "chains/fakecheck/name-free", `chains/bad-keys/keys: unknown key "colour"`,
		"chains/bad-keys/no-hotkey", "chains/bad-keys/needs", "chains/bad-keys/param-name", "chains/bad-keys/param-kind",
		"chains/untested/tested", "chains/missing-plugin/commands",
	} {
		if !strings.Contains(out, "FAIL  "+want) {
			t.Errorf("didn't catch %s", want)
		}
	}
	if strings.Contains(out, "chains/check-fake-page/") {
		t.Errorf("the good chain failed")
	}
	if strings.Count(out, "FAIL  ") != 9 {
		t.Errorf("want exactly 9 failures")
	}
	if t.Failed() {
		t.Log(out)
	}
}
