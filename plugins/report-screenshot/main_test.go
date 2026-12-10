package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astr4liteEx/report-plugins/internal/reporttest"
)

var png = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR")

// fakeEnv is a Linux desktop with nothing installed; clipboard tools
// write clip to their output file.
func fakeEnv(vars map[string]string, tools ...string) env {
	return env{
		goos:   "linux",
		getenv: func(k string) string { return vars[k] },
		lookPath: func(name string) (string, error) {
			for _, t := range tools {
				if t == name {
					return "/usr/bin/" + name, nil
				}
			}
			return "", errors.New("not found")
		},
		run: func(ctx context.Context, out, name string, args ...string) error {
			return os.WriteFile(out, png, 0o644)
		},
	}
}

// shot runs report-screenshot on a fixture copy.
func shot(t *testing.T, e env, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), description(), args, strings.NewReader(stdin), &stdout, &stderr, e)
	return code, stdout.String(), stderr.String()
}

func setup(t *testing.T) (string, string) {
	t.Helper()
	reporttest.ReportBin(t)
	root := reporttest.Report(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	img := filepath.Join(t.TempDir(), "My Shot.png")
	os.WriteFile(img, png, 0o644)
	return root, img
}

func TestAddAndLink(t *testing.T) {
	root, img := setup(t)
	e := fakeEnv(nil)
	code, out, stderr := shot(t, e, "", "F-002", "--caption", "TLS 1.0 handshake!", img)
	name := "F-002-01-tls-1-0-handshake.png"
	if code != 0 || !strings.Contains(stderr, "added to F-002 poc: ![TLS 1.0 handshake!](evidence/"+name+")") {
		t.Fatalf("exit %d\n%s\n%s", code, out, stderr)
	}
	if _, err := os.Stat(filepath.Join(root, "findings/evidence", name)); err != nil {
		t.Error(err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "findings/tls-weak.md"))
	if !strings.Contains(string(b), "![TLS 1.0 handshake!](evidence/"+name+")") || !strings.Contains(string(b), "evidence/"+name) {
		t.Errorf("not linked:\n%s", b)
	}
	if !strings.Contains(out, `"kind":"finding"`) {
		t.Errorf("stdout %s", out)
	}

	// The next is 02; a name already on disk but not listed is skipped.
	os.WriteFile(filepath.Join(root, "findings/evidence/F-002-02-again.png"), png, 0o644)
	if code, _, stderr = shot(t, e, "", "F-002", "--caption", "again", "--no-link", img); code != 0 || !strings.Contains(stderr, "not linked: evidence/F-002-03-again.png") {
		t.Errorf("exit %d %s", code, stderr)
	}
}

func TestPageAndDryRun(t *testing.T) {
	root, img := setup(t)
	before, _ := os.ReadFile(filepath.Join(root, "pages/P-001-executive-summary.md"))
	code, _, stderr := shot(t, fakeEnv(nil), "", "P-001", "--caption", "overview", "--dry-run", img)
	if code != 0 || !strings.Contains(stderr, "would add to P-001 body: ![overview](evidence/P-001-01-overview.png)") {
		t.Errorf("exit %d %s", code, stderr)
	}
	after, _ := os.ReadFile(filepath.Join(root, "pages/P-001-executive-summary.md"))
	if !bytes.Equal(before, after) {
		t.Error("--dry-run wrote")
	}
	if code, _, stderr = shot(t, fakeEnv(nil), "", "P-001", "--caption", "overview", img); code != 0 {
		t.Errorf("exit %d %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(root, "pages/evidence/P-001-01-overview.png")); err != nil {
		t.Error(err)
	}
}

func TestClipboardAndPrompt(t *testing.T) {
	root, _ := setup(t)
	e := fakeEnv(map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, "wl-paste")
	e.terminal = true
	code, _, stderr := shot(t, e, "from the clipboard\n", "F-003", "--clipboard")
	if code != 0 || !strings.Contains(stderr, "Caption: ") {
		t.Fatalf("exit %d %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(root, "findings/evidence/F-003-01-from-the-clipboard.png")); err != nil {
		t.Error(err)
	}
	e.terminal = false
	if code, _, stderr = shot(t, e, "", "F-003", "--clipboard"); code != 2 || !strings.Contains(stderr, "--caption is required") {
		t.Errorf("no caption off a terminal: exit %d %s", code, stderr)
	}
}

func TestRefusals(t *testing.T) {
	_, img := setup(t)
	dir := t.TempDir()
	text := filepath.Join(dir, "notes.txt")
	os.WriteFile(text, []byte("hello there, not an image"), 0o644)
	big := filepath.Join(dir, "big.png")
	os.WriteFile(big, append(png, make([]byte, 2048)...), 0o644)
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"F-002", "--caption", "x", text}, 2, "not a PNG"},
		{[]string{"F-002", "--caption", "x", "--max-size", "1KB", big}, 2, "over 1KB"},
		{[]string{"F-002", "--caption", "x", img, "--clipboard"}, 2, "not both"},
		{[]string{"F-002", "--caption", "x"}, 2, "give the image"},
		{[]string{"X-1", "--caption", "x", img}, 2, "isn't a finding or page ID"},
		{[]string{"F-404", "--caption", "x", img}, 1, "no such finding: F-404"},
		{[]string{"F-002", "--caption", "x", filepath.Join(dir, "gone.png")}, 3, "no such file"},
	} {
		if code, _, stderr := shot(t, fakeEnv(nil), "", c.args...); code != c.code || !strings.Contains(stderr, c.want) {
			t.Errorf("%v: exit %d %s", c.args, code, stderr)
		}
	}
}

func TestImageType(t *testing.T) {
	dir := t.TempDir()
	for head, want := range map[string]string{
		"\x89PNG\r\n\x1a\nxxxx":        ".png",
		"\xff\xd8\xff\xe0xxxxxx":       ".jpg",
		"GIF89axxxxxx":                 ".gif",
		"GIF87axxxxxx":                 ".gif",
		"RIFF\x00\x00\x00\x00WEBPVP8 ": ".webp",
		"RIFF\x00\x00\x00\x00WAVEfmt ": "",
		"%PDF-1.7":                     "",
		"":                             "",
	} {
		p := filepath.Join(dir, "f")
		os.WriteFile(p, []byte(head), 0o644)
		if got, _ := imageType(p); got != want {
			t.Errorf("%q: %q, want %q", head, got, want)
		}
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Login bypass (admin)":    "login-bypass-admin",
		"  --Ünïcode!!  ":         "n-code",
		"!!!":                     "screenshot",
		strings.Repeat("ab ", 30): "ab-ab-ab-ab-ab-ab-ab-ab-ab-ab-ab-ab-ab-a",
	} {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanPath(t *testing.T) {
	for _, c := range []struct {
		in   string
		wsl  bool
		want string
	}{
		{`'/home/me/My Shot.png'`, false, "/home/me/My Shot.png"},
		{`"/home/me/My Shot.png"`, false, "/home/me/My Shot.png"},
		{`/home/me/My\ Shot\ \(1\).png`, false, "/home/me/My Shot (1).png"},
		{`file:///home/me/My%20Shot.png`, false, "/home/me/My Shot.png"},
		{"  /tmp/a.png\n", false, "/tmp/a.png"},
		{`C:\Users\me\Pictures\a b.png`, true, "/mnt/c/Users/me/Pictures/a b.png"},
		{`'D:\shots\a.png'`, true, "/mnt/d/shots/a.png"},
		{`\\wsl.localhost\Debian\home\me\a.png`, true, "/home/me/a.png"},
		{`\\wsl$\Ubuntu\tmp\a.png`, true, "/tmp/a.png"},
		{`C:\Users\a.png`, false, `C:Usersa.png`},
	} {
		if got := cleanPath(c.in, c.wsl); got != c.want {
			t.Errorf("cleanPath(%q, %v) = %q, want %q", c.in, c.wsl, got, c.want)
		}
	}
}

func TestNextNumber(t *testing.T) {
	refs := []string{"evidence/F-003-login.png", "evidence/F-003-01-a.png", "findings/evidence/F-003-07-b.png", "evidence/F-0031-09-c.png", "evidence/F-003-xx-d.png"}
	if n := nextNumber("F-003", refs, 0); n != 8 {
		t.Errorf("%d, want 8 (gaps aren't filled)", n)
	}
	if n := nextNumber("F-003", nil, 1); n != 2 {
		t.Errorf("%d", n)
	}
}

func TestPickClipboard(t *testing.T) {
	for _, c := range []struct {
		e    env
		want string
	}{
		{env{goos: "darwin"}, "osascript"},
		{fakeEnv(map[string]string{"WAYLAND_DISPLAY": "w", "DISPLAY": ":0"}, "wl-paste", "xclip"), "wl-paste"},
		{fakeEnv(map[string]string{"WAYLAND_DISPLAY": "w", "DISPLAY": ":0"}, "xclip"), "xclip"},
		{fakeEnv(map[string]string{"DISPLAY": ":0"}, "wl-paste", "xclip"), "xclip"},
		{func() env { e := fakeEnv(nil, "powershell.exe", "wslpath"); e.wsl = true; return e }(), "powershell.exe"},
		{func() env {
			e := fakeEnv(map[string]string{"DISPLAY": ":0"}, "powershell.exe", "wslpath")
			e.wsl = true
			return e
		}(), "powershell.exe"},
	} {
		got, err := pickClipboard(c.e)
		if err != nil || got.name != c.want {
			t.Errorf("%+v: %q %v, want %s", c.e.goos, got.name, err, c.want)
		}
	}
	for vars, want := range map[string]string{"": "no desktop session", "WAYLAND_DISPLAY": "install wl-clipboard", "DISPLAY": "install xclip"} {
		if _, err := pickClipboard(fakeEnv(map[string]string{vars: "x"})); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", vars, err)
		}
	}
}

func TestSize(t *testing.T) {
	for in, want := range map[string]int64{"50MB": 50 << 20, "512kb": 512 << 10, "2GB": 2 << 30, "1000": 1000} {
		if got, err := size(in); err != nil || got != want {
			t.Errorf("%s: %d %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "0", "5 TB", "-1MB", "big"} {
		if _, err := size(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
