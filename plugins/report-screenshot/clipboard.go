package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
)

const clipboardTimeout = 20 * time.Second

// clipboard is one way to read an image off the clipboard into a file.
type clipboard struct {
	name    string
	capture func(ctx context.Context, e env, to string) error
}

// pickClipboard chooses the clipboard source for this system: osascript
// on macOS; on Linux wl-paste under Wayland, then xclip under X, then
// Windows' clipboard through powershell.exe under WSL.
func pickClipboard(e env) (clipboard, error) {
	has := func(name string) bool { _, err := e.lookPath(name); return err == nil }
	if e.goos == "darwin" {
		return clipboard{"osascript", func(ctx context.Context, e env, to string) error {
			script := []string{
				"-e", fmt.Sprintf("set f to open for access (POSIX file %q) with write permission", to),
				"-e", "try",
				"-e", "write (the clipboard as «class PNGf») to f",
				"-e", "on error",
				"-e", "close access f",
				"-e", `error "no image on the clipboard"`,
				"-e", "end try",
				"-e", "close access f",
			}
			return e.run(ctx, "", "osascript", script...)
		}}, nil
	}
	if e.getenv("WAYLAND_DISPLAY") != "" && has("wl-paste") {
		return clipboard{"wl-paste", func(ctx context.Context, e env, to string) error {
			return e.run(ctx, to, "wl-paste", "--no-newline", "--type", "image/png")
		}}, nil
	}
	if e.getenv("DISPLAY") != "" && has("xclip") {
		return clipboard{"xclip", func(ctx context.Context, e env, to string) error {
			return e.run(ctx, to, "xclip", "-selection", "clipboard", "-target", "image/png", "-out")
		}}, nil
	}
	if e.wsl && has("powershell.exe") && has("wslpath") {
		return clipboard{"powershell.exe", func(ctx context.Context, e env, to string) error {
			// Windows can't write into the Linux temp folder by a /tmp
			// path: give it the \\wsl.localhost\ form of the file.
			win, err := exec.CommandContext(ctx, "wslpath", "-w", to).Output()
			if err != nil {
				return fmt.Errorf("wslpath: %v", err)
			}
			path := strings.ReplaceAll(strings.TrimSpace(string(win)), "'", "''")
			script := "Add-Type -AssemblyName System.Windows.Forms,System.Drawing; " +
				"$i = [System.Windows.Forms.Clipboard]::GetImage(); " +
				"if ($i -eq $null) { [Console]::Error.WriteLine('no image on the clipboard'); exit 1 }; " +
				"$i.Save('" + path + "', [System.Drawing.Imaging.ImageFormat]::Png)"
			return e.run(ctx, "", "powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-Command", script)
		}}, nil
	}
	var why string
	switch {
	case e.getenv("WAYLAND_DISPLAY") != "":
		why = "install wl-clipboard for wl-paste"
	case e.getenv("DISPLAY") != "":
		why = "install xclip"
	case e.wsl:
		why = "powershell.exe isn't on PATH (WSL's Windows interop is off?)"
	default:
		why = "no desktop session: no WAYLAND_DISPLAY or DISPLAY"
	}
	return clipboard{}, fmt.Errorf("can't read the clipboard: %s; or save the image and give its path", why)
}

// system is the real environment.
func system() env {
	return env{
		goos:     runtime.GOOS,
		getenv:   os.Getenv,
		lookPath: exec.LookPath,
		wsl:      isWSL(),
		terminal: term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stderr.Fd()),
		run:      runTool,
	}
}

func isWSL() bool {
	if os.Getenv("WSL_DISTRO_NAME") != "" {
		return true
	}
	b, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return strings.Contains(strings.ToLower(string(b)), "microsoft")
}

// runTool runs a clipboard tool, its stdout into the file out if given.
// Its stderr's first line explains a failure.
func runTool(ctx context.Context, out, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 2 * time.Second
	var errOut strings.Builder
	cmd.Stderr = &errOut
	if out != "" {
		f, err := os.Create(out)
		if err != nil {
			return err
		}
		defer f.Close()
		cmd.Stdout = f
	}
	err := cmd.Run()
	if ctx.Err() != nil {
		return errors.New("timed out")
	}
	if err != nil {
		if msg, _, _ := strings.Cut(strings.TrimSpace(errOut.String()), "\n"); msg != "" {
			return errors.New(msg)
		}
		return err
	}
	return nil
}
