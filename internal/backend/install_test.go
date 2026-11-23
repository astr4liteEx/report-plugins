package backend

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	rptplugins "github.com/astr4liteEx/rpt-plugins"
)

func tarball(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestInstall(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("RPT_PLUGINS_BACKENDS", "")
	t.Setenv("PATH", t.TempDir())
	archive := tarball(t, map[string]string{"LICENSE": "MIT", "./tool": "#!/bin/sh\necho tool 1.2.3\n"})
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Write(archive)
	}))
	defer srv.Close()
	a := rptplugins.Asset{URL: srv.URL + "/tool-1.2.3.tar.gz", SHA256: sum(archive), Path: "tool"}

	p, fresh, err := Install(context.Background(), srv.Client(), "tool", "1.2.3", a)
	if err != nil || !fresh || p != PrivatePath("tool", "1.2.3") {
		t.Fatalf("install: %s %v %v", p, fresh, err)
	}
	b, err := Lookup("tool", "1.2.3")
	if err != nil || b.Path != p || !b.Pinned {
		t.Errorf("Lookup after Install: %+v %v", b, err)
	}
	if w := b.CheckVersion(context.Background(), "--version"); w != "" {
		t.Errorf("the installed tool doesn't run: %s", w)
	}
	if _, fresh, err := Install(context.Background(), srv.Client(), "tool", "1.2.3", a); fresh || err != nil || hits != 1 {
		t.Errorf("second install: fresh %v err %v hits %d", fresh, err, hits)
	}
}

func TestInstallRefusesBadChecksum(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	archive := tarball(t, map[string]string{"tool": "x"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(archive) }))
	defer srv.Close()
	a := rptplugins.Asset{URL: srv.URL + "/t.tar.gz", SHA256: strings.Repeat("0", 64), Path: "tool"}
	if _, _, err := Install(context.Background(), srv.Client(), "tool", "1", a); err == nil || !strings.Contains(err.Error(), "nothing installed") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(PrivatePath("tool", "1")); !os.IsNotExist(err) {
		t.Errorf("installed anyway")
	}
}

func TestInstallMissingMember(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	archive := tarball(t, map[string]string{"../tool": "x", "other": "y"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(archive) }))
	defer srv.Close()
	a := rptplugins.Asset{URL: srv.URL + "/t.tar.gz", SHA256: sum(archive), Path: "tool"}
	if _, _, err := Install(context.Background(), srv.Client(), "tool", "1", a); err == nil || !strings.Contains(err.Error(), "holds no file tool") {
		t.Errorf("err = %v", err)
	}
}

func TestInstallHTTPError(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	a := rptplugins.Asset{URL: srv.URL + "/t.tar.gz", SHA256: strings.Repeat("0", 64), Path: "tool"}
	if _, _, err := Install(context.Background(), srv.Client(), "tool", "1", a); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("err = %v", err)
	}
}
