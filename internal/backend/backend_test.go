package backend

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fake writes an executable shell script named name into dir.
func fake(t *testing.T, dir, name, script string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLookupOrder(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	t.Setenv("RPT_PLUGINS_BACKENDS", filepath.Join(root, "env"))
	t.Setenv("PATH", filepath.Join(root, "path"))

	if _, err := Lookup("tool", "1.2.3"); !errors.As(err, new(*Missing)) {
		t.Fatalf("nothing installed: %v, want Missing", err)
	}
	if err := (&Missing{Name: "tool"}).Error(); err != "tool not found; run rpt plugins-setup backends" {
		t.Errorf("Missing text: %s", err)
	}

	onPath := fake(t, filepath.Join(root, "path"), "tool", "")
	b, _ := Lookup("tool", "1.2.3")
	if b.Path != onPath || b.Pinned {
		t.Errorf("PATH: %+v", b)
	}
	private := fake(t, filepath.Join(root, "data", "rpt-plugins", "backends", "tool-1.2.3"), "tool", "")
	if b, _ = Lookup("tool", "1.2.3"); b.Path != private || !b.Pinned {
		t.Errorf("private folder: %+v", b)
	}
	if b, _ = Lookup("tool", "9.9.9"); b.Path != onPath {
		t.Errorf("another version's folder must not count: %+v", b)
	}
	env := fake(t, filepath.Join(root, "env"), "tool", "")
	if b, _ = Lookup("tool", "1.2.3"); b.Path != env {
		t.Errorf("RPT_PLUGINS_BACKENDS: %+v", b)
	}
}

func TestRunIsolated(t *testing.T) {
	root := t.TempDir()
	p := fake(t, root, "tool", `
echo "home=$HOME"
echo "cfg=$XDG_CONFIG_HOME"
echo "pwd=$(pwd)"
echo "secret=${BETTERLEAKS_CONFIG:-unset}"
echo "extra=$EXTRA"
cat staged.txt
echo oops >&2
exit 1
`)
	t.Setenv("BETTERLEAKS_CONFIG", "/hostile.toml")
	t.Setenv("HOME", "/home/hostile")
	b := &Backend{Name: "tool", Path: p}
	res, err := b.Run(context.Background(), Opts{
		Env: []string{"EXTRA=yes"},
		Stage: func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "staged.txt"), []byte("staged\n"), 0o600)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	out := string(res.Stdout)
	if res.Code != 1 || string(res.Stderr) != "oops\n" {
		t.Errorf("code %d stderr %q", res.Code, res.Stderr)
	}
	for _, bad := range []string{"/home/hostile", "/hostile.toml"} {
		if strings.Contains(out, bad) {
			t.Errorf("leaked %s:\n%s", bad, out)
		}
	}
	for _, want := range []string{"secret=unset", "extra=yes", "staged", "/work\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	// The throwaway folders are gone afterwards.
	for l := range strings.Lines(out) {
		if dir, ok := strings.CutPrefix(strings.TrimSpace(l), "home="); ok {
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Errorf("%s still exists", dir)
			}
		}
	}
}

func TestRunTimeout(t *testing.T) {
	p := fake(t, t.TempDir(), "slow", "sleep 5\n")
	b := &Backend{Name: "slow", Path: p}
	start := time.Now()
	_, err := b.Run(context.Background(), Opts{Timeout: 200 * time.Millisecond})
	var to *TimedOut
	if !errors.As(err, &to) {
		t.Fatalf("err = %v, want TimedOut", err)
	}
	if time.Since(start) > 4*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
}

func TestRunCrash(t *testing.T) {
	p := fake(t, t.TempDir(), "crash", "echo dying >&2\nkill -SEGV $$\n")
	_, err := (&Backend{Name: "crash", Path: p}).Run(context.Background(), Opts{})
	var c *Crashed
	if !errors.As(err, &c) || !strings.Contains(err.Error(), "dying") {
		t.Fatalf("err = %v, want Crashed with stderr", err)
	}
}

func TestCheckVersion(t *testing.T) {
	p := fake(t, t.TempDir(), "tool", `echo "tool 0.4.0 (abc)"`)
	b := &Backend{Name: "tool", Version: "0.3.5", Path: p}
	if w := b.CheckVersion(context.Background(), "--version"); w != "tool 0.4.0 found, tested with 0.3.5" {
		t.Errorf("warning = %q", w)
	}
	b.Version = "v0.4.0"
	if w := b.CheckVersion(context.Background(), "--version"); w != "" {
		t.Errorf("match warned: %q", w)
	}
	b.Version, b.Pinned = "0.3.5", true
	if w := b.CheckVersion(context.Background(), "--version"); w != "" {
		t.Errorf("pinned copy warned: %q", w)
	}
}
