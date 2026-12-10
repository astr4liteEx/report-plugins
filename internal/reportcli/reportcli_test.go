package reportcli

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/astr4liteEx/report-plugins/internal/reporttest"
)

// mdFiles counts the .md files in the fixture copy's folder, so the tests
// keep up as the fixture gains findings and pages.
func mdFiles(t *testing.T, root, dir string) int {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(root, dir, "*.md"))
	if err != nil || len(m) == 0 {
		t.Fatalf("no %s in the fixture: %v", dir, err)
	}
	return len(m)
}

func TestRead(t *testing.T) {
	reporttest.ReportBin(t)
	root := reporttest.Report(t)
	ctx := context.Background()
	findings, pages := mdFiles(t, root, "findings"), mdFiles(t, root, "pages")

	it, err := Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(it.Findings) != findings || len(it.Pages) != pages {
		t.Fatalf("got %d findings, %d pages; want %d and %d", len(it.Findings), len(it.Pages), findings, pages)
	}
	if got := len(it.Files()); got != findings+pages {
		t.Errorf("Files: %d, want %d", got, findings+pages)
	}
	for _, f := range it.Files() {
		if !filepath.IsAbs(f) {
			t.Errorf("file %s isn't absolute", f)
		}
	}
	if p := it.Pages[0]; p.Lines == nil || p.Lines.Body != 5 || Rel(root, p.Lines.File) != "pages/P-001-executive-summary.md" {
		t.Errorf("page lines: %+v", p.Lines)
	}

	it, err = Read(ctx, "P-001", "F-003", "F-404")
	if err != nil {
		t.Fatal(err)
	}
	if len(it.Findings) != 1 || len(it.Pages) != 1 || len(it.Missing) != 1 || it.Missing[0].Rule != "exists" {
		t.Errorf("by ID: %d findings, %d pages, missing %+v", len(it.Findings), len(it.Pages), it.Missing)
	}
}

func TestReadSkipsBrokenFiles(t *testing.T) {
	reporttest.ReportBin(t)
	root := reporttest.Report(t)
	findings := mdFiles(t, root, "findings")
	if err := os.WriteFile(filepath.Join(root, "findings", "broken.md"), []byte("---\nid: [\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	it, err := Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(it.Findings) != findings || len(it.Skipped) != 1 || it.Skipped[0].Rule != "readable" {
		t.Errorf("got %d findings, skipped %+v", len(it.Findings), it.Skipped)
	}
}

func TestConfigRootEvidence(t *testing.T) {
	reporttest.ReportBin(t)
	root := reporttest.Report(t)
	ctx := context.Background()
	c, err := Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Severities) != 5 || c.Rev == "" || c.Lines == nil {
		t.Errorf("config: %+v", c)
	}
	got, err := Root(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := filepath.EvalSymlinks(root); got != root && got != want {
		t.Errorf("Root = %s, want %s", got, root)
	}
	ev, err := Evidence(ctx, "F-003")
	if err != nil || len(ev) == 0 {
		t.Errorf("evidence: %v %+v", err, ev)
	}
}

func TestNoReport(t *testing.T) {
	reporttest.ReportBin(t)
	t.Chdir(t.TempDir())
	_, err := Root(context.Background())
	if !IsFailed(err) {
		t.Errorf("outside a report: %v, want a Failed", err)
	}
	_, err = Read(context.Background())
	if !IsFailed(err) {
		t.Errorf("Read outside a report: %v, want a Failed", err)
	}
}

func TestRel(t *testing.T) {
	if got := Rel("/r", "/r/findings/a.md"); got != "findings/a.md" {
		t.Error(got)
	}
	if got := Rel("/r", "/elsewhere/a.md"); got != "/elsewhere/a.md" {
		t.Error(got)
	}
}
