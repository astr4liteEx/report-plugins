package reportplugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDocsNoStaleNames keeps the two names that had drifted out of the
// user-facing docs and comments: the backend variable is PROSECHECK_BACKENDS,
// and the shared package is reportcli.
func TestDocsNoStaleNames(t *testing.T) {
	walkText(t, func(path string, b []byte) {
		for _, stale := range []string{"THEMIS" + "_BACKENDS", "rpt" + "cli"} {
			if strings.Contains(string(b), stale) {
				t.Errorf("%s still names %s", path, stale)
			}
		}
	})
}

// TestDocsInstallAndGateClaims holds the honest claims: the source path is a
// sibling workspace, and the check gate names its expected set and its
// independent reads.
func TestDocsInstallAndGateClaims(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	top := read("README.md")
	for _, want := range []string{
		"sibling checkouts", "release archive", "four stock checkers",
		"independent reads, not a snapshot", "PROSECHECK_BACKENDS",
	} {
		if !strings.Contains(top, want) {
			t.Errorf("README.md doesn't state %q", want)
		}
	}
	if strings.Contains(top, "go install ...@latest") {
		t.Error("README.md still advertises a self-contained @latest source install")
	}
	check := read("plugins/report-check/README.md")
	for _, want := range []string{
		"Independent reads, not a snapshot", "complete stock gate",
		"check/checkerMissing", "check/checkerIncompatible",
		"check/noProblems", "x-check.checkers: []",
	} {
		if !strings.Contains(check, want) {
			t.Errorf("report-check README doesn't state %q", want)
		}
	}
	chains := read("chains/README.md")
	for _, want := range []string{"format: 1", "report_tui", "missing or incompatible expected checker", "independent reads, not a snapshot"} {
		if !strings.Contains(chains, want) {
			t.Errorf("chains README doesn't state %q", want)
		}
	}
}

// TestChainsPackVersioned holds the pack's compatibility claim to its actual
// header: report-tui reads format 1 and drops the file outside the range.
func TestChainsPackVersioned(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("chains", "report-plugins.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"format: 1\n", "requires:\n", `report_tui: ">=0.3.0 <1.0.0"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("chains/report-plugins.yaml has no %q", want)
		}
	}
}

// walkText calls fn for every tracked text file a user reads or a test keeps:
// Markdown, Go, shell and the versions pin.
func walkText(t *testing.T, fn func(string, []byte)) {
	t.Helper()
	err := filepath.WalkDir(".", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".cache", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(path) {
		case ".md", ".go", ".sh", ".yaml":
		case "":
			if filepath.Base(path) != "versions" {
				return nil
			}
		default:
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fn(path, b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
