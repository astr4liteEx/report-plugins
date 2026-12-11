package checker

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astr4liteEx/prosecheck/backend"

	"github.com/astr4liteEx/report-plugins/internal/problems"
)

func fakeBackend(t *testing.T) *backend.Backend {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho 'tool 9.9.9'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &backend.Backend{Name: "tool", Version: "1.0.0", Path: path}
}

// A non-pinned backend at another version is a machine-readable warning with
// its path and both versions, not only a line of stderr.
func TestBackendVersionWarning(t *testing.T) {
	b := fakeBackend(t)
	var stdout, stderr bytes.Buffer
	out := problems.New("x", &stdout, &stderr)
	BackendVersion(context.Background(), out, "x", b, "--version")
	rec := stdout.String()
	for _, want := range []string{`"rule":"x/backendVersion"`, `"level":"warning"`, "9.9.9", b.Path, "tested with 1.0.0"} {
		if !strings.Contains(rec, want) {
			t.Errorf("no %q in %q", want, rec)
		}
	}
	if !strings.Contains(stderr.String(), "[x/backendVersion]") {
		t.Errorf("no stderr line: %q", stderr.String())
	}
}

// The pinned copy is the tested version; it stays quiet.
func TestBackendVersionPinnedIsQuiet(t *testing.T) {
	b := fakeBackend(t)
	b.Pinned = true
	var stdout, stderr bytes.Buffer
	out := problems.New("x", &stdout, &stderr)
	BackendVersion(context.Background(), out, "x", b, "--version")
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Errorf("pinned backend warned: stdout %q stderr %q", stdout.String(), stderr.String())
	}
}
