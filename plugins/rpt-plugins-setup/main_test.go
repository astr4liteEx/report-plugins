package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/astr4liteEx/checks"
	"github.com/astr4liteEx/checks/backend"

	rptplugins "github.com/astr4liteEx/rpt-plugins"
)

func setup(t *testing.T, args ...string) (int, string, string, *checks.Versions) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	body := []byte("#!/bin/sh\necho tool 1.0.0\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(body) }))
	t.Cleanup(srv.Close)
	s := sha256.Sum256(body)
	pins := checks.Versions{Checks: "v0.1.0", Backends: map[string]checks.Backend{
		"tool": {Version: "1.0.0", Assets: map[string]checks.Asset{
			runtime.GOOS + "/" + runtime.GOARCH: {URL: srv.URL + "/tool", SHA256: hex.EncodeToString(s[:]), Path: "tool"},
		}},
	}}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), description(), srv.Client(), pins, args, &stdout, &stderr)
	return code, stdout.String(), stderr.String(), &pins
}

func TestBackends(t *testing.T) {
	code, stdout, stderr, _ := setup(t, "backends")
	want := "tool 1.0.0: installed at " + backend.PrivatePath("tool", "1.0.0") + "\n"
	if code != 0 || stdout != want {
		t.Errorf("exit %d stdout %q stderr %q, want %q", code, stdout, stderr, want)
	}
}

func TestUsage(t *testing.T) {
	if code, _, stderr, _ := setup(t, "everything"); code != 2 || !strings.Contains(stderr, "usage: rpt plugins-setup") {
		t.Errorf("exit %d: %s", code, stderr)
	}
}

func TestUnsupportedPlatform(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	pins := checks.Versions{Backends: map[string]checks.Backend{"tool": {Version: "1", Assets: map[string]checks.Asset{"plan9/mips": {}}}}}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), description(), http.DefaultClient, pins, []string{"backends"}, &stdout, &stderr)
	if code != 3 || strings.Count(stderr.String(), "\n") != 1 || !strings.Contains(stderr.String(), "no tool 1 build for "+runtime.GOOS) {
		t.Errorf("exit %d: %q", code, stderr.String())
	}
}

// Every pinned backend has a build for each supported platform.
func TestPinsCoverPlatforms(t *testing.T) {
	for name, b := range checks.Pins().Backends {
		for _, p := range []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64"} {
			if _, ok := b.Assets[p]; !ok {
				t.Errorf("%s has no %s build", name, p)
			}
		}
	}
}

// chains installs the shipped chains, header first, rewriting the file whole
// and leaving config.yaml alone.
func TestChains(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	dir := filepath.Join(cfg, "rpt-tui", "chains.d")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(cfg, "rpt-tui", "config.yaml"), []byte("theme: charm\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "rpt-plugins.yaml"), []byte("chains: {old: {steps: [true]}}\n"), 0o644)
	code, stdout, stderr, _ := setup(t, "chains")
	path := filepath.Join(dir, "rpt-plugins.yaml")
	if code != 0 || stdout != "chains: installed at "+path+"\n" {
		t.Fatalf("exit %d stdout %q stderr %q", code, stdout, stderr)
	}
	got, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(got), "# Managed by rpt-plugins "+rptplugins.Pins().Repo) || !strings.HasSuffix(string(got), string(rptplugins.Chains)) {
		t.Errorf("chains file:\n%s", got)
	}
	if cfgYAML, _ := os.ReadFile(filepath.Join(cfg, "rpt-tui", "config.yaml")); string(cfgYAML) != "theme: charm\n" {
		t.Errorf("config.yaml changed: %q", cfgYAML)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".rpt-plugins-*")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}
