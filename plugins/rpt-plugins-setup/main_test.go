package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	rptplugins "github.com/astr4liteEx/rpt-plugins"
	"github.com/astr4liteEx/rpt-plugins/internal/backend"
)

func setup(t *testing.T, args ...string) (int, string, string, *rptplugins.Versions) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	body := []byte("#!/bin/sh\necho tool 1.0.0\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(body) }))
	t.Cleanup(srv.Close)
	s := sha256.Sum256(body)
	pins := rptplugins.Versions{Repo: "v0.1.0", Rpt: "v0.2.0", Backends: map[string]rptplugins.Backend{
		"tool": {Version: "1.0.0", Assets: map[string]rptplugins.Asset{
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
	pins := rptplugins.Versions{Backends: map[string]rptplugins.Backend{"tool": {Version: "1", Assets: map[string]rptplugins.Asset{"plan9/mips": {}}}}}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), description(), http.DefaultClient, pins, []string{"backends"}, &stdout, &stderr)
	if code != 3 || strings.Count(stderr.String(), "\n") != 1 || !strings.Contains(stderr.String(), "no tool 1 build for "+runtime.GOOS) {
		t.Errorf("exit %d: %q", code, stderr.String())
	}
}

// Every pinned backend has a build for each supported platform.
func TestPinsCoverPlatforms(t *testing.T) {
	for name, b := range rptplugins.Pins().Backends {
		for _, p := range []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64"} {
			if _, ok := b.Assets[p]; !ok {
				t.Errorf("%s has no %s build", name, p)
			}
		}
	}
}
