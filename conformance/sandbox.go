package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	rptplugins "github.com/astr4liteEx/rpt-plugins"
	"github.com/astr4liteEx/rpt-plugins/internal/backend"
)

// Sandbox is the world a plugin runs in: a throwaway HOME, XDG_* and cache,
// the built plugins and the pinned rpt on PATH, and nothing else from the
// caller's environment except where the backends are.
type Sandbox struct {
	Dir  string // everything below lives here
	Bin  string // the built plugins
	Rpt  string // the pinned rpt
	Home string
	// Fixture is testdata/report; each run gets a fresh copy.
	Fixture string
	// Backends holds a link to each pinned backend found on this machine,
	// given to plugins as RPT_PLUGINS_BACKENDS.
	Backends string
	// Found are the backends linked there, by name.
	Found map[string]string
}

func newSandbox(dir, rpt, fixture string) (*Sandbox, error) {
	s := &Sandbox{Dir: dir, Bin: filepath.Join(dir, "bin"), Rpt: rpt, Fixture: fixture}
	s.Home = filepath.Join(dir, "home")
	for _, d := range []string{s.Bin, s.Home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	// Plugins call back into rpt by name when RPT_BIN is unset.
	if err := os.Symlink(rpt, filepath.Join(s.Bin, "rpt")); err != nil {
		return nil, err
	}
	s.Backends = filepath.Join(dir, "backends")
	s.Found = map[string]string{}
	if err := os.MkdirAll(s.Backends, 0o755); err != nil {
		return nil, err
	}
	for name, pin := range rptplugins.Pins().Backends {
		b, err := backend.Lookup(name, pin.Version)
		if err != nil {
			continue // the plugin's runs will say it's missing
		}
		if err := os.Symlink(b.Path, filepath.Join(s.Backends, name)); err != nil {
			return nil, err
		}
		s.Found[name] = b.Path
	}
	return s, nil
}

// Env is the scrubbed environment for a run, with home as HOME, plus extra:
// PATH holds the plugins, rpt and the system folders, and the pinned
// backends come through RPT_PLUGINS_BACKENDS, which hideBackends leaves
// out.
func (s *Sandbox) Env(home string, hideBackends bool, extra ...string) []string {
	env := []string{
		"PATH=" + strings.Join([]string{s.Bin, "/usr/local/bin", "/usr/bin", "/bin"}, string(os.PathListSeparator)),
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"),
		"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
		"XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"),
		"LANG=C.UTF-8",
		"TMPDIR=" + filepath.Join(s.Dir, "tmp"),
	}
	if !hideBackends {
		env = append(env, "RPT_PLUGINS_BACKENDS="+s.Backends)
	}
	return append(env, extra...)
}

// NewHome makes a fresh home folder for one run.
func (s *Sandbox) NewHome() (string, error) {
	h, err := os.MkdirTemp(s.Dir, "home-")
	if err != nil {
		return "", err
	}
	os.MkdirAll(filepath.Join(s.Dir, "tmp"), 0o755)
	return h, nil
}

// NewReport copies the fixture into a fresh folder and returns its path.
func (s *Sandbox) NewReport() (string, error) {
	d, err := os.MkdirTemp(s.Dir, "report-")
	if err != nil {
		return "", err
	}
	d = filepath.Join(d, "report")
	return d, os.CopyFS(d, os.DirFS(s.Fixture))
}

// Exec is one finished process.
type Exec struct {
	Stdout, Stderr []byte
	Code           int
	Took           time.Duration
	TimedOut       bool
}

// Cmd is a process to run in the sandbox.
type Cmd struct {
	Args    []string // Args[0] is looked up in the sandbox's bin
	Dir     string
	Env     []string
	Stdin   io.Reader
	Timeout time.Duration
}

func (s *Sandbox) Run(c Cmd) (Exec, error) {
	timeout := c.Timeout
	if timeout == 0 {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	prog := c.Args[0]
	if !strings.Contains(prog, "/") {
		prog = filepath.Join(s.Bin, prog)
	}
	cmd := exec.CommandContext(ctx, prog, c.Args[1:]...)
	cmd.Dir, cmd.Env, cmd.Stdin = c.Dir, c.Env, c.Stdin
	if cmd.Stdin == nil {
		cmd.Stdin = strings.NewReader("") // no stdin: /dev/null's EOF, never a terminal
	}
	cmd.WaitDelay = time.Second
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	start := time.Now()
	err := cmd.Run()
	e := Exec{Stdout: out.Bytes(), Stderr: errOut.Bytes(), Took: time.Since(start)}
	if ctx.Err() == context.DeadlineExceeded {
		e.TimedOut = true
		e.Code = -1
		return e, nil
	}
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		e.Code = ee.ExitCode()
		return e, nil
	}
	if err != nil {
		return e, fmt.Errorf("%s: %w", c.Args[0], err)
	}
	return e, nil
}

// RunTerminal runs c with stdout on a pseudo-terminal, through script(1),
// and returns what the terminal showed. ok is false when script isn't
// available.
func (s *Sandbox) RunTerminal(c Cmd) (out []byte, ok bool, err error) {
	script, err := exec.LookPath("script")
	if err != nil {
		return nil, false, nil
	}
	prog := c.Args[0]
	if !strings.Contains(prog, "/") {
		prog = filepath.Join(s.Bin, prog)
	}
	line := shellQuote(append([]string{prog}, c.Args[1:]...)) + " </dev/null 2>/dev/null"
	e, err := s.Run(Cmd{Args: []string{script, "-qec", line, "/dev/null"}, Dir: c.Dir, Env: append(c.Env, "TERM=dumb"), Timeout: c.Timeout})
	return e.Stdout, true, err
}

func shellQuote(args []string) string {
	q := make([]string, len(args))
	for i, a := range args {
		q[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(q, " ")
}
