// Package backend finds a wrapped tool (a backend, in rpt's glossary),
// checks its version against the versions file, and runs it isolated: a
// throwaway HOME, XDG_* and working folder, and an environment with nothing
// but what the run needs, so no setting the user, the report or the
// environment holds can change what it reports.
package backend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	rptplugins "github.com/astr4liteEx/rpt-plugins"
)

// Timeout is how long one backend call may run unless the caller says
// otherwise; past it, the check couldn't run (exit 3).
const Timeout = 120 * time.Second

// SetupCommand is what a user runs to fetch the pinned backends.
const SetupCommand = "rpt plugins-setup backends"

// Backend is a backend found on this machine.
type Backend struct {
	Name    string // its executable's name, as the versions file keys it
	Version string // the pinned version
	Path    string // the executable found
	// Pinned is true when Path is in rpt-plugins' own backends folder,
	// which holds only the pinned version.
	Pinned bool
}

// Missing is a backend that isn't installed: exit 3 with its message.
type Missing struct{ Name string }

func (e *Missing) Error() string {
	return fmt.Sprintf("%s not found; run %s", e.Name, SetupCommand)
}

// TimedOut is a backend call that ran past its time and was stopped.
type TimedOut struct {
	Name  string
	After time.Duration
}

func (e *TimedOut) Error() string {
	return fmt.Sprintf("%s took longer than %s and was stopped", e.Name, e.After)
}

// Crashed is a backend that died on a signal or couldn't be started.
type Crashed struct {
	Name   string
	Err    error
	Stderr string
}

func (e *Crashed) Unwrap() error { return e.Err }

func (e *Crashed) Error() string {
	msg := fmt.Sprintf("%s failed: %v", e.Name, e.Err)
	if l := firstLine(e.Stderr); l != "" {
		msg += ": " + l
	}
	return msg
}

// Find looks for the backend name pinned in the versions file.
func Find(name string) (*Backend, error) {
	pin, ok := rptplugins.Pins().Backends[name]
	if !ok {
		return nil, fmt.Errorf("backend %s isn't pinned in the versions file", name)
	}
	return Lookup(name, pin.Version)
}

// Lookup looks for backend name at version, in order:
// $RPT_PLUGINS_BACKENDS/<name>, then rpt-plugins' backends folder
// (<data>/rpt-plugins/backends/<name>-<version>/<name>, where data is
// $XDG_DATA_HOME or ~/.local/share), then PATH.
func Lookup(name, version string) (*Backend, error) {
	b := &Backend{Name: name, Version: version}
	if dir := os.Getenv("RPT_PLUGINS_BACKENDS"); dir != "" {
		if p := filepath.Join(dir, name); isExecutable(p) {
			b.Path = p
			return b, nil
		}
	}
	if DataDir() != "" {
		if p := PrivatePath(name, version); isExecutable(p) {
			b.Path, b.Pinned = p, true
			return b, nil
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		b.Path = p
		return b, nil
	}
	return nil, &Missing{Name: name}
}

// DataDir is $XDG_DATA_HOME, else ~/.local/share, or "" with neither.
func DataDir() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return d
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, ".local", "share")
	}
	return ""
}

func isExecutable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0
}

var versionRE = regexp.MustCompile(`\d+\.\d+(\.\d+)?`)

// CheckVersion runs the backend with args (such as --version) and compares
// the first version number it prints with the pin. It returns a warning for
// people, or "" when they match or the backend is the pinned copy. A
// mismatch never stops a check.
func (b *Backend) CheckVersion(ctx context.Context, args ...string) string {
	if b.Pinned {
		return ""
	}
	res, err := b.Run(ctx, Opts{Args: args, Timeout: 10 * time.Second})
	if err != nil {
		return fmt.Sprintf("%s: couldn't read its version (%v), tested with %s", b.Name, err, b.Version)
	}
	found := versionRE.FindString(string(res.Stdout) + " " + string(res.Stderr))
	if found == "" {
		return fmt.Sprintf("%s: couldn't read its version, tested with %s", b.Name, b.Version)
	}
	if found == strings.TrimPrefix(b.Version, "v") {
		return ""
	}
	return fmt.Sprintf("%s %s found, tested with %s", b.Name, found, b.Version)
}

// Opts is one backend call.
type Opts struct {
	Args  []string
	Stdin io.Reader
	// Env adds NAME=value entries to the scrubbed environment.
	Env []string
	// Stage, when set, is called with the working folder before the
	// backend starts, to write the config, word list or staged files the
	// call passes explicitly. Run returns its error unchanged.
	Stage func(dir string) error
	// Timeout overrides the package Timeout.
	Timeout time.Duration
}

// Result is how a backend call ended. A non-zero Code is not an error:
// most backends exit 1 when they find something.
type Result struct {
	Stdout, Stderr []byte
	Code           int
}

// Run calls the backend isolated: in a fresh working folder, with a
// throwaway HOME and XDG_* folders, TMPDIR inside it, and an environment
// holding only PATH, LANG, NO_COLOR and opts.Env. Everything is removed
// afterwards. A signal, a start failure or the timeout is an error; any
// exit code is a Result.
func (b *Backend) Run(ctx context.Context, opts Opts) (Result, error) {
	tmp, err := os.MkdirTemp("", "rpt-plugins-"+b.Name+"-")
	if err != nil {
		return Result{}, &Crashed{Name: b.Name, Err: err}
	}
	defer os.RemoveAll(tmp)
	dirs := map[string]string{
		"HOME":            filepath.Join(tmp, "home"),
		"XDG_CONFIG_HOME": filepath.Join(tmp, "home", ".config"),
		"XDG_CACHE_HOME":  filepath.Join(tmp, "home", ".cache"),
		"XDG_DATA_HOME":   filepath.Join(tmp, "home", ".local", "share"),
		"XDG_STATE_HOME":  filepath.Join(tmp, "home", ".local", "state"),
		"TMPDIR":          filepath.Join(tmp, "tmp"),
	}
	work := filepath.Join(tmp, "work")
	env := []string{"PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8", "LC_ALL=C.UTF-8", "NO_COLOR=1"}
	for k, d := range dirs {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return Result{}, &Crashed{Name: b.Name, Err: err}
		}
		env = append(env, k+"="+d)
	}
	if err := os.MkdirAll(work, 0o700); err != nil {
		return Result{}, &Crashed{Name: b.Name, Err: err}
	}
	if opts.Stage != nil {
		if err := opts.Stage(work); err != nil {
			return Result{}, err // the caller's own error, as it gave it
		}
	}
	timeout := cmp(opts.Timeout, Timeout)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, b.Path, opts.Args...)
	cmd.Dir, cmd.Env, cmd.Stdin = work, append(env, opts.Env...), opts.Stdin
	cmd.WaitDelay = 2 * time.Second
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	res := Result{Stdout: out.Bytes(), Stderr: errOut.Bytes()}
	if ctx.Err() == context.DeadlineExceeded {
		return res, &TimedOut{Name: b.Name, After: timeout}
	}
	if err != nil {
		if ee, ok := errors.AsType[*exec.ExitError](err); ok && ee.Exited() {
			res.Code = ee.ExitCode()
			return res, nil
		}
		return res, &Crashed{Name: b.Name, Err: err, Stderr: errOut.String()}
	}
	return res, nil
}

func cmp(d, fallback time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return fallback
}

func firstLine(s string) string {
	for l := range strings.Lines(s) {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}
