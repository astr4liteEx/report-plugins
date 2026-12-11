// Command report-check runs report validate and every checker plugin on a report,
// in parallel, and merges what they print:
// `report check [<id>...] [--only a,b] [--skip a,b] [--strict] [--timeout 5m]`.
//
// It finds no problems of its own about the report, so it declares no
// role: a tool running every checker (report-tui's c) doesn't run it as well.
// The gate requires the four stock checkers unless x-check.checkers names the
// expected set; --only replaces that set for one run, and --skip narrows what
// runs. Community checkers are included when they are expected, or when an
// explicit empty set says "whatever is installed". A named checker that is
// missing, shadowed or incompatible is an error problem: the gate never passes
// quietly without it. Their records pass through unchanged, validate's first
// and then by name; a checker that fails doesn't stop the others. A checker
// that exits 1 without printing a problem is a warning, which --strict fails.
// The exit code is the worst: 3 over 1 over 0.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/astr4liteEx/report/sdk"

	reportplugins "github.com/astr4liteEx/report-plugins"
	"github.com/astr4liteEx/report-plugins/internal/problems"
	"github.com/astr4liteEx/report-plugins/internal/reportcli"
	"github.com/astr4liteEx/report-plugins/internal/settings"
)

const command = "check"

// stock is the complete stock gate: these four checkers are required unless
// x-check.checkers names another expected set.
var stock = []string{"lint", "spag", "style", "secrets"}

// defaultTimeout is how long one checker may run.
const defaultTimeout = 5 * time.Minute

//go:embed describe.json
var describeJSON []byte

// config is x-check.
type config struct {
	Checkers []string `json:"checkers,omitzero"`
	Strict   bool     `json:"strict,omitzero"`
	Timeout  string   `json:"timeout,omitzero"`
}

func description() sdk.Description {
	var d sdk.Description
	if err := json.Unmarshal(describeJSON, &d); err != nil {
		panic(err)
	}
	d.Version = reportplugins.Pins().Repo
	return d
}

func main() {
	d := description()
	sdk.Main(sdk.Plugin{Description: d, Run: func(args []string, _ io.Reader, stdout, stderr io.Writer) int {
		return run(context.Background(), d, args, stdout, stderr)
	}})
}

// flags are the command line.
type flags struct {
	ids, only, skip []string
	strict          bool
	timeout         string
}

func parse(args []string) (flags, error) {
	var f flags
	list := func(v string) []string {
		var out []string
		for n := range strings.SplitSeq(v, ",") {
			if n = strings.TrimSpace(n); n != "" {
				out = append(out, n)
			}
		}
		return out
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(a, "=")
		value := func() (string, error) {
			if hasVal {
				return val, nil
			}
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s needs a value", name)
			}
			i++
			return args[i], nil
		}
		var err error
		var v string
		switch {
		case name == "--only":
			v, err = value()
			f.only = append(f.only, list(v)...)
		case name == "--skip":
			v, err = value()
			f.skip = append(f.skip, list(v)...)
		case name == "--timeout":
			f.timeout, err = value()
		case a == "--strict":
			f.strict = true
		case strings.HasPrefix(a, "-"):
			return f, fmt.Errorf("unknown flag %s", a)
		default:
			f.ids = append(f.ids, a)
		}
		if err != nil {
			return f, err
		}
	}
	return f, nil
}

// job is one command report-check runs: report validate or report <checker>.
type job struct {
	name string // "validate", or the checker's command name
	args []string

	stdout, stderr []byte
	code           int
	failed         string // why it couldn't check, when it couldn't
}

// prog is the name the job's stderr lines start with.
func (j *job) prog() string {
	if j.name == "validate" {
		return "report"
	}
	return "report-" + j.name
}

func run(ctx context.Context, d sdk.Description, args []string, stdout, stderr io.Writer) int {
	out := problems.New(command, stdout, stderr)
	f, err := parse(args)
	if err != nil {
		out.Notice("%v\nusage: %s", err, d.Usage)
		return problems.ExitUsage
	}
	var cfg config
	loaded, err := settings.Load(ctx, command, d.Schemas.Config, &cfg)
	if err != nil {
		return out.Fail("%v", err)
	}
	for _, w := range loaded.Warnings {
		out.Notice("%s", w)
	}
	out.Strict = f.strict || cfg.Strict
	timeout := defaultTimeout
	for _, t := range []struct{ v, from string }{{cfg.Timeout, "x-check.timeout"}, {f.timeout, "--timeout"}} {
		if t.v == "" {
			continue
		}
		dur, err := time.ParseDuration(t.v)
		if err != nil || dur <= 0 {
			if t.from == "--timeout" {
				out.Notice("--timeout %s: give a duration such as 90s or 5m\nusage: %s", t.v, d.Usage)
				return problems.ExitUsage
			}
			return out.Fail("%v", loaded.Bad(fmt.Sprintf("%q isn't a duration such as 90s or 5m", t.v), "timeout"))
		}
		timeout = dur
	}

	all, installed, err := checkers(ctx)
	if err != nil {
		return out.Fail("%v", err)
	}
	for _, n := range append(slices.Clone(f.only), f.skip...) {
		info, ok := all[n]
		if !ok || !info.checker {
			out.Notice("%s isn't a checker report knows (report help lists them: %s)\nusage: %s", n, strings.Join(installed, ", "), d.Usage)
			return problems.ExitUsage
		}
	}
	// expected is the set the gate requires. --only replaces it for the run;
	// x-check.checkers replaces it for the report; otherwise the complete
	// stock gate is required. An explicit empty list requires only whatever
	// is installed.
	var expected []string
	from := "the complete stock gate"
	switch {
	case len(f.only) > 0:
		expected, from = f.only, "--only"
	case cfg.Checkers != nil && len(cfg.Checkers) == 0:
		expected, from = installed, "x-check.checkers"
	case cfg.Checkers != nil:
		expected, from = cfg.Checkers, "x-check.checkers"
	default:
		expected = stock
	}
	names := make([]string, 0, len(expected))
	seen := map[string]bool{}
	var own []sdk.Problem
	for _, n := range expected {
		info, ok := all[n]
		switch {
		case !ok || !info.checker:
			own = append(own, sdk.Problem{Rule: command + "/checkerMissing", Level: sdk.Error,
				Message: fmt.Sprintf("%s needs %s, which isn't installed or isn't a checker (report help lists them)", from, n)})
		case info.shadowed:
			own = append(own, sdk.Problem{Rule: command + "/checkerIncompatible", Level: sdk.Error,
				Message: fmt.Sprintf("%s needs %s, which a built-in command shadows", from, n)})
		case !info.compatible:
			own = append(own, sdk.Problem{Rule: command + "/checkerIncompatible", Level: sdk.Error,
				Message: fmt.Sprintf("%s needs %s, which is installed but incompatible with this report; install a matching report-plugins release", from, n)})
		default:
			if !seen[n] {
				seen[n] = true
				names = append(names, n)
			}
		}
	}
	names = slices.DeleteFunc(names, func(n string) bool { return slices.Contains(f.skip, n) })
	slices.Sort(names)

	jobs := []*job{{name: "validate", args: append([]string{"validate"}, f.ids...)}}
	for _, n := range names {
		jobs = append(jobs, &job{name: n, args: append([]string{n}, f.ids...)})
	}
	runAll(ctx, jobs, timeout)

	if out.Diag() {
		if root, err := reportcli.Root(ctx); err == nil {
			out.Source = source(root, jobs)
		}
	}
	failed := false
	for _, j := range jobs {
		if report(out, stdout, stderr, j) {
			failed = true
		}
	}
	for _, p := range own {
		out.Add(p)
	}
	code := out.Flush()
	if failed {
		return problems.ExitFailed
	}
	return code
}

// checkerInfo is what report's help says about one extension command. A
// checker that is installed but incompatible never appears in the default
// help list, so the gate asks for --all to tell "missing" from "incompatible".
type checkerInfo struct {
	checker    bool
	compatible bool
	shadowed   bool
}

// checkers are every extension command report knows, by name, and the
// compatible, non-shadowed checkers among them, sorted. report-check itself
// is left out.
func checkers(ctx context.Context) (map[string]checkerInfo, []string, error) {
	res, err := sdk.Call(ctx, nil, "help", "--all", "--json")
	if err != nil {
		return nil, nil, err
	}
	if res.Code != 0 {
		return nil, nil, fmt.Errorf("report help --all --json failed (exit %d): %s", res.Code, strings.TrimSpace(res.Stderr))
	}
	all := map[string]checkerInfo{}
	var installed []string
	for _, rec := range res.Records {
		var c sdk.Command
		if rec.Kind != "command" || json.Unmarshal(rec.Raw, &c) != nil {
			continue
		}
		if c.Source != sdk.SourceExtension || c.Name == command {
			continue
		}
		info := checkerInfo{
			checker:    slices.Contains(c.Roles, sdk.RoleChecker),
			compatible: !c.Incompatible,
			shadowed:   c.Shadowed,
		}
		all[c.Name] = info
		if info.checker && info.compatible && !info.shadowed {
			installed = append(installed, c.Name)
		}
	}
	slices.Sort(installed)
	return all, installed, nil
}

// runAll runs the jobs, at most one per CPU at once, each with the
// timeout.
func runAll(ctx context.Context, jobs []*job, timeout time.Duration) {
	sem := make(chan struct{}, max(runtime.NumCPU(), 1))
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			jctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			cmd := exec.CommandContext(jctx, sdk.Bin(), j.args...)
			cmd.WaitDelay = 5 * time.Second
			var o, e bytes.Buffer
			cmd.Stdout, cmd.Stderr = &o, &e
			err := cmd.Run()
			j.stdout, j.stderr = o.Bytes(), e.Bytes()
			var ee *exec.ExitError
			switch {
			case errors.Is(jctx.Err(), context.DeadlineExceeded):
				j.failed = fmt.Sprintf("timed out after %s", timeout)
			case errors.As(err, &ee):
				j.code = ee.ExitCode()
			case err != nil:
				j.failed = err.Error()
			}
			if j.failed == "" && j.code >= problems.ExitUsage {
				// report may warn about trust before the checker's own line;
				// the last non-empty line is the checker's reason.
				why := lastLine(j.stderr)
				if why == "" {
					why = "no reason given"
				}
				j.failed = fmt.Sprintf("exit %d: %s", j.code, why)
			}
		})
	}
	wg.Wait()
}

// report passes on one job's records and stderr, adds report-check's own
// problems about it, and reports whether it couldn't check.
func report(out *problems.Out, stdout, stderr io.Writer, j *job) bool {
	var dup []string // the stderr lines its problems became
	bad, found := 0, 0
	for rec, err := range sdk.Records(bytes.NewReader(j.stdout)) {
		if err != nil {
			// A line that isn't a record is skipped; a read that fails
			// ends the stream.
			bad++
			if _, ok := errors.AsType[*sdk.LineError](err); ok {
				continue
			}
			break
		}
		if out.Records() {
			stdout.Write(append(rec.Raw, '\n'))
		}
		if rec.Kind != sdk.KindProblem {
			continue
		}
		var p sdk.Problem
		if json.Unmarshal(rec.Raw, &p) != nil {
			continue
		}
		found++
		out.Seen(p)
		dup = append(dup, stderrLines(j.prog(), p)...)
	}
	// Its stderr comes through as it wrote it. In the terminal view the
	// lines its problems became are left out: the view shows them.
	for l := range strings.Lines(string(j.stderr)) {
		if out.Diag() && slices.Contains(dup, strings.TrimRight(l, "\r\n")) {
			continue
		}
		if !strings.HasSuffix(l, "\n") {
			l += "\n"
		}
		io.WriteString(stderr, l)
	}
	if bad > 0 {
		out.Add(sdk.Problem{Rule: command + "/badOutput", Level: sdk.Warning,
			Message: fmt.Sprintf("report %s printed %s that aren't records; left out", j.name, plural(bad, "line"))})
	}
	if j.failed == "" && j.code == problems.ExitProblems && found == 0 {
		// Exit 1 means "problems found"; an empty stream says it couldn't
		// say which. Warning by default for community checkers, failed by
		// --strict so a gate can rely on it.
		out.Add(sdk.Problem{Rule: command + "/noProblems", Level: sdk.Warning,
			Message: fmt.Sprintf("report %s exited 1 but printed no problems", j.name)})
	}
	if j.failed != "" {
		out.Add(sdk.Problem{Rule: command + "/checkerFailed", Level: sdk.Error,
			Message: fmt.Sprintf("report %s couldn't check: %s", j.name, j.failed)})
		return true
	}
	return false
}

// stderrLines are the forms a problem's stderr line takes: the protocol's
// (report-lint: path:line:col: warning: message [rule]) and report's own
// (report: path:line: message).
func stderrLines(prog string, p sdk.Problem) []string {
	warn := ""
	if p.Level != sdk.Error {
		warn = "warning: "
	}
	where := p.Path
	if p.Line > 0 {
		where += fmt.Sprintf(":%d", p.Line)
	}
	return []string{problems.Text(strings.TrimPrefix(prog, "report-"), p), fmt.Sprintf("%s: %s: %s%s", prog, where, warn, p.Message)}
}

// source reads the source lines the terminal view shows, from the report.
// A secret is never shown: where report-secrets (or any secrets/ rule) found
// one, its span is masked, or the whole line held back when it has none.
func source(root string, jobs []*job) problems.Source {
	type span struct{ from, to int }
	secret := map[string][]span{} // path:line
	for _, j := range jobs {
		for rec, err := range sdk.Records(bytes.NewReader(j.stdout)) {
			if err != nil || rec.Kind != sdk.KindProblem {
				continue
			}
			var p sdk.Problem
			if json.Unmarshal(rec.Raw, &p) != nil || !strings.HasPrefix(p.Rule, "secrets/") {
				continue
			}
			key := fmt.Sprintf("%s:%d", p.Path, p.Line)
			if p.Column < 1 {
				secret[key] = append(secret[key], span{0, -1})
				continue
			}
			end := p.EndColumn
			if end < p.Column {
				end = -1
			}
			secret[key] = append(secret[key], span{p.Column - 1, end})
		}
	}
	return func(path string, n int) (string, bool) {
		if path == "-" || filepath.IsAbs(path) {
			return "", false
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			return "", false
		}
		lines := strings.Split(string(data), "\n")
		if n > len(lines) {
			return "", false
		}
		line := []byte(strings.TrimRight(lines[n-1], "\r"))
		for _, s := range secret[fmt.Sprintf("%s:%d", path, n)] {
			if s.from == 0 && s.to == -1 {
				return "", false
			}
			to := s.to
			if to < 0 || to > len(line) {
				to = len(line)
			}
			for i := s.from; i < to; i++ {
				line[i] = '*'
			}
		}
		return string(line), true
	}
}

func lastLine(b []byte) string {
	var last string
	for l := range strings.Lines(string(b)) {
		if text := strings.TrimSpace(l); text != "" {
			last = text
		}
	}
	return last
}

func firstLine(b []byte) string {
	for l := range strings.Lines(string(b)) {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
