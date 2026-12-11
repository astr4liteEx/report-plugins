package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/astr4liteEx/report/sdk"

	"github.com/astr4liteEx/report-plugins/internal/problems"
	"github.com/astr4liteEx/report-plugins/internal/settings"
)

// Plugin is one plugin under test.
type Plugin struct {
	Command string // as in report <command>
	Dir     string // plugins/report-<command>
	Spec    Spec
	Desc    sdk.Description
	raw     []byte // its --describe line
}

func (p *Plugin) has(role string) bool { return slices.Contains(p.Desc.Roles, role) }
func (p *Plugin) exe() string          { return "report-" + p.Command }

// Result collects one plugin's checks.
type Result struct {
	Plugin  string
	Passed  []string
	Failed  []string
	Skipped []string
	verbose bool
}

func (r *Result) check(name string, ok bool, format string, args ...any) bool {
	if ok {
		r.Passed = append(r.Passed, name)
		return true
	}
	r.Failed = append(r.Failed, name+": "+fmt.Sprintf(format, args...))
	return false
}

func (r *Result) fail(name, format string, args ...any) {
	r.check(name, false, format, args...)
}

func (r *Result) skip(name, why string) {
	r.Skipped = append(r.Skipped, name+": "+why)
}

// Harness holds what every plugin's checks share.
type Harness struct {
	Root    string // the repo
	Box     *Sandbox
	Schemas *Schemas
	Version sdk.VersionInfo // the pinned report's
	Repo    string          // this repo's version
	Update  bool            // rewrite golden files instead of comparing
	Expect  string          // where golden files live (testdata/expect)
	Chains  string          // where the chains file is (chains/)
}

// run runs the plugin in report with a fresh home.
func (h *Harness) run(p *Plugin, report string, stdin []byte, args []string, extraEnv ...string) (Exec, error) {
	home, err := h.Box.NewHome()
	if err != nil {
		return Exec{}, err
	}
	var in *bytes.Reader
	if stdin != nil {
		in = bytes.NewReader(stdin)
	}
	c := Cmd{Args: append([]string{p.exe()}, args...), Dir: report, Env: h.Box.Env(home, false, extraEnv...)}
	if in != nil {
		c.Stdin = in
	}
	return h.Box.Run(c)
}

// report runs the pinned report in report, with the plugins on PATH.
func (h *Harness) report(report string, args ...string) (Exec, error) {
	home, err := h.Box.NewHome()
	if err != nil {
		return Exec{}, err
	}
	return h.Box.Run(Cmd{Args: append([]string{"report"}, args...), Dir: report, Env: h.Box.Env(home, false)})
}

// Check runs every check that applies to p.
func (h *Harness) Check(p *Plugin) *Result {
	r := &Result{Plugin: p.Command}
	if !h.describe(p, r) {
		return r // nothing else can be judged without --describe
	}
	h.listed(p, r)
	h.helpAndComplete(p, r)
	h.goldenRuns(p, r)
	if p.has(sdk.RoleChecker) {
		h.checker(p, r)
	}
	if p.Desc.Input == "records" {
		h.recordsIn(p, r)
	}
	if len(p.Spec.Backends) > 0 {
		h.missingBackend(p, r)
	}
	return r
}

// describe: one JSON line within 2 s, the repo's version, requires that
// fits the pinned report, the same bytes under hostile settings, and the
// plugin's describe.json when it has one.
func (h *Harness) describe(p *Plugin, r *Result) bool {
	report, err := h.Box.NewReport()
	if err != nil {
		r.fail("describe", "%v", err)
		return false
	}
	e, err := h.run(p, report, nil, []string{"--describe"})
	if err != nil {
		r.fail("describe", "%v", err)
		return false
	}
	if !r.check("describe/exit", e.Code == 0, "exit %d: %s", e.Code, firstLine(e.Stderr)) {
		return false
	}
	r.check("describe/fast", e.Took <= 2*time.Second, "took %s, more than 2s", e.Took)
	lines := nonEmptyLines(e.Stdout)
	if !r.check("describe/one-line", len(lines) == 1 && bytes.HasSuffix(e.Stdout, []byte("\n")), "want one JSON line, got %d lines", len(lines)) {
		return false
	}
	p.raw = lines[0]
	if err := json.Unmarshal(p.raw, &p.Desc); !r.check("describe/json", err == nil, "%v", err) {
		return false
	}
	d := p.Desc
	r.check("describe/summary", strings.TrimSpace(d.Summary) != "", "no summary")
	r.check("describe/usage", strings.HasPrefix(d.Usage, "report "+p.Command), "usage %q doesn't start with %q", d.Usage, "report "+p.Command)
	r.check("describe/version", d.Version == h.Repo, "version %q, want the repo's %q", d.Version, h.Repo)
	r.check("describe/requires", d.Requires == nil || d.Requires.Fits(h.Version),
		"requires %s doesn't fit report %s %s", requiresString(d.Requires), h.Version.Version, versionString(h.Version))
	r.check("describe/requires-closed", requiresClosed(d.Requires),
		"required ranges must close with a max: %s", requiresString(d.Requires))
	for _, role := range d.Roles {
		r.check("describe/roles", slices.Contains([]string{sdk.RoleSource, sdk.RoleFilter, sdk.RoleConverter, sdk.RoleChecker, sdk.RoleSink, sdk.RoleRenderer}, role), "unknown role %q", role)
	}
	if d.Schemas != nil && len(d.Schemas.Config) > 0 {
		_, err := settings.Compile(p.Command, d.Schemas.Config)
		r.check("describe/config-schema", err == nil, "%v", err)
	}
	if want, err := os.ReadFile(filepath.Join(p.Dir, "describe.json")); err == nil {
		r.check("describe/matches-describe.json", sameDescribe(p.raw, want), "--describe differs from %s (apart from version)", filepath.Join(p.Dir, "describe.json"))
	}
	// Under hostile settings the answer must be byte-identical: report caches it.
	hostile, home, err := h.hostile(p)
	if err == nil {
		e2, err := h.Box.Run(Cmd{Args: []string{p.exe(), "--describe"}, Dir: hostile, Env: h.Box.Env(home, false, hostileEnv(home)...)})
		r.check("describe/hostile", err == nil && bytes.Equal(e2.Stdout, e.Stdout), "--describe changes with hostile settings planted")
	}
	return true
}

func requiresString(rq *sdk.Requires) string {
	if rq == nil {
		return "(none)"
	}
	var parts []string
	for _, kind := range slices.Sorted(maps.Keys(rq.SchemaVersions)) {
		r := rq.SchemaVersions[kind]
		parts = append(parts, fmt.Sprintf("%s %s", kind, r.String()))
	}
	if rq.Format != nil {
		parts = append(parts, "format "+rq.Format.String())
	}
	if len(parts) == 0 {
		return "(none)"
	}
	return strings.Join(parts, ", ")
}

func versionString(v sdk.VersionInfo) string {
	var parts []string
	for _, kind := range slices.Sorted(maps.Keys(v.SchemaVersions)) {
		parts = append(parts, fmt.Sprintf("%s %d", kind, v.SchemaVersions[kind]))
	}
	return "(" + strings.Join(parts, ", ") + fmt.Sprintf("; format %d)", v.Format)
}

func requiresClosed(rq *sdk.Requires) bool {
	if rq == nil {
		return true
	}
	if len(rq.Extra) > 0 {
		return false
	}
	for _, r := range rq.SchemaVersions {
		if r.Max == 0 {
			return false
		}
	}
	return rq.Format == nil || rq.Format.Max != 0
}

// sameDescribe compares two --describe answers as JSON, ignoring version.
func sameDescribe(a, b []byte) bool {
	var x, y map[string]any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	delete(x, "version")
	delete(y, "version")
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return bytes.Equal(xa, ya)
}

// listed: report help --json lists it as a plugin, not shadowed, not
// incompatible.
func (h *Harness) listed(p *Plugin, r *Result) {
	report, err := h.Box.NewReport()
	if err != nil {
		r.fail("help/listed", "%v", err)
		return
	}
	e, err := h.report(report, "help", "--all", "--json")
	if err != nil || e.Code != 0 {
		r.fail("help/listed", "report help --all --json: exit %d %v: %s", e.Code, err, firstLine(e.Stderr))
		return
	}
	for _, l := range nonEmptyLines(e.Stdout) {
		var c sdk.Command
		if json.Unmarshal(l, &c) != nil || c.Name != p.Command {
			continue
		}
		r.check("help/listed", c.Source == sdk.SourceExtension && !c.Shadowed && !c.Incompatible,
			"report help lists it with source %q, shadowed %v, incompatible %v", c.Source, c.Shadowed, c.Incompatible)
		return
	}
	r.fail("help/listed", "report help --all --json doesn't list %s", p.Command)
}

// helpAndComplete: --help shows the usage, __complete ends with a
// directive, and an unknown flag is a usage error.
func (h *Harness) helpAndComplete(p *Plugin, r *Result) {
	report, err := h.Box.NewReport()
	if err != nil {
		r.fail("help", "%v", err)
		return
	}
	e, err := h.run(p, report, nil, []string{"--help"})
	r.check("help/exit", err == nil && e.Code == 0, "--help: exit %d", e.Code)
	r.check("help/usage", bytes.Contains(e.Stdout, []byte(p.Desc.Usage)) || bytes.Contains(e.Stderr, []byte(p.Desc.Usage)), "--help doesn't show the usage %q", p.Desc.Usage)

	e, err = h.run(p, report, nil, []string{"__complete", ""})
	lines := nonEmptyLines(e.Stdout)
	r.check("complete", err == nil && e.Code == 0 && len(lines) > 0 && bytes.HasPrefix(lines[len(lines)-1], []byte(":")),
		"__complete '' must end with a :<directive> line (exit %d)", e.Code)

	before, _ := snapshot(report)
	e, err = h.run(p, report, nil, []string{"--no-such-flag-for-conformance"})
	r.check("usage/unknown-flag", err == nil && e.Code == problems.ExitUsage, "an unknown flag: exit %d, want 2", e.Code)
	after, _ := snapshot(report)
	r.check("usage/unknown-flag-changes-nothing", before.Diff(after) == "", "an unknown flag changed the report:\n%s", before.Diff(after))
}

// stdinFor builds a run's stdin.
func (h *Harness) stdinFor(report, stdin string) ([]byte, error) {
	switch stdin {
	case "":
		return nil, nil
	case "assemble":
		e, err := h.report(report, "assemble")
		if err != nil {
			return nil, err
		}
		if e.Code != 0 && e.Code != 1 {
			return nil, fmt.Errorf("report assemble: exit %d: %s", e.Code, firstLine(e.Stderr))
		}
		return e.Stdout, nil
	default:
		return os.ReadFile(filepath.Join(h.Root, "testdata", stdin))
	}
}

// expand replaces $OUT, $REPORT and $TESTDATA in run arguments.
func expand(args []string, report, out, testdata string) []string {
	r := strings.NewReplacer("$OUT", out, "$REPORT", report, "$TESTDATA", testdata)
	res := make([]string, len(args))
	for i, a := range args {
		res[i] = r.Replace(a)
	}
	return res
}

// goldenRuns: each run in conformance.yaml, against a fresh fixture copy,
// gives exactly its golden file; every record is schema-valid, every
// problem also on stderr, and the report changes only for a writer.
func (h *Harness) goldenRuns(p *Plugin, r *Result) {
	for _, run := range p.Spec.Runs {
		name := "run/" + run.Name
		report, err := h.Box.NewReport()
		if err != nil {
			r.fail(name, "%v", err)
			continue
		}
		out := filepath.Join(filepath.Dir(report), "out")
		stdin, err := h.stdinFor(report, run.Stdin)
		if err != nil {
			r.fail(name, "stdin: %v", err)
			continue
		}
		before, _ := snapshot(report)
		e, err := h.run(p, report, stdin, expand(run.Args, report, out, filepath.Join(h.Root, "testdata")), run.Env...)
		if err != nil {
			r.fail(name, "%v", err)
			continue
		}
		if !r.check(name+"/finished", !e.TimedOut && e.Code != problems.ExitFailed && e.Code != problems.ExitUsage,
			"exit %d (timed out %v): %s", e.Code, e.TimedOut, firstLine(e.Stderr)) {
			continue
		}
		after, _ := snapshot(report)
		changes := before.Diff(after)
		if !p.has(sdk.RoleSink) {
			r.check(name+"/report-unchanged", changes == "", "the report changed:\n%s", changes)
		}
		text := run.Output == "text"
		if !text {
			h.records(p, r, name, e, report)
		}
		outTree, _ := snapshot(out)
		got := golden(e, p.has(sdk.RoleChecker) && !text, changes, Tree{}.Diff(outTree), map[string]string{report: "$REPORT", out: "$OUT", h.Box.Dir: "$SANDBOX"})
		path := filepath.Join(h.Expect, run.Name+".txt")
		if h.Update {
			os.MkdirAll(filepath.Dir(path), 0o755)
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				r.fail(name+"/golden", "%v", err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			r.fail(name+"/golden", "no golden file %s (run with -update)", path)
			continue
		}
		r.check(name+"/golden", string(want) == got, "differs from %s:\n%s", path, lineDiffString(string(want), got))
		if p.has(sdk.RoleSink) {
			h.validAfterWrite(r, name, report)
		}
	}
}

// golden is a run as its golden file holds it.
func golden(e Exec, sortStdout bool, reportDiff, outDiff string, paths map[string]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "exit: %d\n--- stdout\n", e.Code)
	// Sorted output drops blank lines; unsorted output (a text mode, a
	// chain's log) is held as written, since its blank lines can matter.
	var lines [][]byte
	if sortStdout {
		lines = nonEmptyLines(e.Stdout)
		slices.SortFunc(lines, bytes.Compare)
	} else {
		for l := range bytes.Lines(e.Stdout) {
			lines = append(lines, bytes.TrimRight(l, "\n"))
		}
	}
	for _, l := range lines {
		b.Write(l)
		b.WriteByte('\n')
	}
	b.WriteString("--- stderr\n")
	errLines := nonEmptyLines(e.Stderr)
	if sortStdout {
		slices.SortFunc(errLines, bytes.Compare)
	}
	for _, l := range errLines {
		b.Write(l)
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "--- report\n%s--- out\n%s", reportDiff, outDiff)
	s := b.String()
	// Longest paths first, so a report inside the sandbox becomes $REPORT.
	keys := make([]string, 0, len(paths))
	for k := range paths {
		keys = append(keys, k)
		if real, err := filepath.EvalSymlinks(k); err == nil && real != k {
			paths[real] = paths[k]
			keys = append(keys, real)
		}
	}
	slices.SortFunc(keys, func(a, b string) int { return len(b) - len(a) })
	for _, k := range keys {
		s = strings.ReplaceAll(s, k, paths[k])
	}
	return s
}

// records: every stdout line is a schema-valid record, and each problem
// this plugin found names it as command and has its line on stderr.
func (h *Harness) records(p *Plugin, r *Result, name string, e Exec, report string) []sdk.Problem {
	var ps []sdk.Problem
	ok := true
	for i, l := range nonEmptyLines(e.Stdout) {
		kind, err := h.Schemas.Check(l)
		if err != nil {
			r.fail(name+"/records", "stdout line %d: %v", i+1, err)
			ok = false
			continue
		}
		if kind != sdk.KindProblem {
			continue
		}
		var pr sdk.Problem
		json.Unmarshal(l, &pr)
		ps = append(ps, pr)
		if pr.Command == p.Command {
			text := problems.Text(p.Command, pr)
			if !bytes.Contains(e.Stderr, []byte(problems.Where(pr))) || !bytes.Contains(e.Stderr, []byte(pr.Message)) {
				r.fail(name+"/stderr", "no stderr line for the problem %s (want something like %q)", problems.Where(pr), text)
				ok = false
			}
		}
	}
	if ok {
		r.Passed = append(r.Passed, name+"/records")
	}
	return ps
}

// validAfterWrite: a writer's change leaves report validate with no errors it
// didn't have on the fixture.
func (h *Harness) validAfterWrite(r *Result, name, report string) {
	fresh, err := h.Box.NewReport()
	if err != nil {
		return
	}
	count := func(dir string) int {
		e, err := h.report(dir, "validate", "--json")
		if err != nil {
			return -1
		}
		n := 0
		for _, l := range nonEmptyLines(e.Stdout) {
			var pr sdk.Problem
			if json.Unmarshal(l, &pr) == nil && pr.Level == sdk.Error {
				n++
			}
		}
		return n
	}
	b, a := count(fresh), count(report)
	r.check(name+"/validate", a <= b, "report validate: %d errors after the write, %d before", a, b)
}

// checker: the run report-tui's c makes (no args, no stdin, stdout a pipe),
// and the promises a checker makes.
func (h *Harness) checker(p *Plugin, r *Result) {
	report, err := h.Box.NewReport()
	if err != nil {
		r.fail("checker", "%v", err)
		return
	}
	before, _ := snapshot(report)
	e, err := h.run(p, report, nil, nil)
	if err != nil || !r.check("checker/c-run", !e.TimedOut && (e.Code == 0 || e.Code == 1), "no args: exit %d (timed out %v): %s", e.Code, e.TimedOut, firstLine(e.Stderr)) {
		return
	}
	after, _ := snapshot(report)
	r.check("checker/report-unchanged", before.Diff(after) == "", "the report changed:\n%s", before.Diff(after))
	ps := h.records(p, r, "checker/c-run", e, report)
	items := h.itemPaths(report)
	errs, warns := 0, 0
	for _, pr := range ps {
		where := problems.Where(pr)
		if pr.Level == sdk.Error {
			errs++
		} else {
			warns++
		}
		if pr.Command != p.Command {
			continue
		}
		r.check("checker/rule", strings.HasPrefix(pr.Rule, p.Command+"/"), "%s: rule %q doesn't start %s/", where, pr.Rule, p.Command)
		r.check("checker/path-relative", !filepath.IsAbs(pr.Path), "%s: path is absolute", where)
		content, err := os.ReadFile(filepath.Join(report, pr.Path))
		if !r.check("checker/path-exists", err == nil, "%s: no such file in the report", where) {
			continue
		}
		n := bytes.Count(content, []byte("\n"))
		if len(content) > 0 && !bytes.HasSuffix(content, []byte("\n")) {
			n++
		}
		r.check("checker/line", pr.Line <= n, "%s: line past the file's end (%d lines)", where, n)
		r.check("checker/column", pr.Column == 0 || pr.Line > 0, "%s: a column without a line", where)
		if _, item := items[pr.Path]; item {
			r.check("checker/rev", pr.Rev != "", "%s: a problem about a finding or page needs its rev", where)
		}
	}
	wantCode := 0
	if errs > 0 {
		wantCode = 1
	}
	r.check("checker/exit", e.Code == wantCode, "exit %d with %d errors and %d warnings, want %d", e.Code, errs, warns, wantCode)

	// --strict fails on warnings, but keeps their level.
	es, err := h.run(p, report, nil, []string{"--strict"})
	strictCode := wantCode
	if warns > 0 {
		strictCode = 1
	}
	r.check("checker/strict", err == nil && es.Code == strictCode, "--strict: exit %d, want %d", es.Code, strictCode)

	h.byID(p, r, ps)
	h.terminal(p, r, len(ps) > 0)
	h.brokenFile(p, r)
	h.settingsChecks(p, r)
	h.hostileRun(p, r, e.Stdout)
}

// byID: an ID argument limits the output to that file (and report.yaml).
func (h *Harness) byID(p *Plugin, r *Result, ps []sdk.Problem) {
	report, err := h.Box.NewReport()
	if err != nil {
		return
	}
	ids := h.itemPaths(report)
	tried := map[string]bool{}
	for _, pr := range ps {
		id, ok := ids[pr.Path]
		if !ok || tried[id] {
			continue
		}
		tried[id] = true
		e, err := h.run(p, report, nil, []string{id})
		if err != nil {
			r.fail("checker/by-id", "%v", err)
			continue
		}
		// The item's own evidence is part of it (report-secrets scans it).
		own := h.evidencePaths(report, id)
		var bad []string
		got := 0
		for _, l := range nonEmptyLines(e.Stdout) {
			var q sdk.Problem
			if json.Unmarshal(l, &q) != nil {
				continue
			}
			if q.Path == pr.Path {
				got++
			} else if q.Path != settings.ReportFile && !own[q.Path] {
				bad = append(bad, q.Path)
			}
		}
		r.check("checker/by-id", len(bad) == 0 && got > 0, "report-%s %s: problems in %v, and %d in %s", p.Command, id, bad, got, pr.Path)
	}
	if len(tried) == 0 {
		r.skip("checker/by-id", "the fixture gives this checker no problem in a finding or page")
	}
}

// itemPaths maps each finding and page file, relative to the report, to its
// ID.
func (h *Harness) itemPaths(report string) map[string]string {
	ids := map[string]string{}
	for _, kind := range []string{"finding", "page"} {
		e, err := h.report(report, kind, "get", "--json")
		if err != nil {
			continue
		}
		for _, l := range nonEmptyLines(e.Stdout) {
			var v struct{ Kind, ID, Path string }
			if json.Unmarshal(l, &v) == nil && v.ID != "" {
				ids[v.Path] = v.ID
			}
		}
	}
	return ids
}

// evidencePaths are the evidence files a finding or page links, relative
// to the report.
func (h *Harness) evidencePaths(report, id string) map[string]bool {
	out := map[string]bool{}
	e, err := h.report(report, "evidence", "get", "--json", id)
	if err != nil {
		return out
	}
	for _, l := range nonEmptyLines(e.Stdout) {
		var v struct{ Path string }
		if json.Unmarshal(l, &v) == nil && v.Path != "" {
			out[v.Path] = true
		}
	}
	return out
}

// terminal: on a terminal the output is for people, never records. Both
// streams are the terminal, as for a person: problems may show on either
// (report shows them on stderr).
func (h *Harness) terminal(p *Plugin, r *Result, expectOutput bool) {
	report, err := h.Box.NewReport()
	if err != nil {
		return
	}
	home, _ := h.Box.NewHome()
	out, ok, err := h.Box.RunTerminal(Cmd{Args: []string{p.exe()}, Dir: report, Env: h.Box.Env(home, false)})
	if !ok {
		r.skip("checker/terminal", "script(1) isn't installed")
		return
	}
	if err != nil {
		r.fail("checker/terminal", "%v", err)
		return
	}
	for _, l := range nonEmptyLines(out) {
		var v map[string]any
		if json.Unmarshal(bytes.TrimSpace(l), &v) == nil && v["kind"] != nil {
			r.fail("checker/terminal", "a record on a terminal: %s", l)
			return
		}
	}
	r.check("checker/terminal", !expectOutput || len(bytes.TrimSpace(out)) > 0, "nothing shown on a terminal, though there are problems")
}

// brokenFile: a finding report can't read is skipped with a notice, not
// reported (report validate does that), and the rest is still checked.
func (h *Harness) brokenFile(p *Plugin, r *Result) {
	report, err := h.Box.NewReport()
	if err != nil {
		return
	}
	broken := filepath.Join(report, "findings", "conformance-broken.md")
	if err := os.WriteFile(broken, []byte("---\nid: [\n---\n"), 0o644); err != nil {
		r.fail("checker/broken-file", "%v", err)
		return
	}
	e, err := h.run(p, report, nil, nil)
	if err != nil {
		r.fail("checker/broken-file", "%v", err)
		return
	}
	r.check("checker/broken-file", e.Code == 0 || e.Code == 1, "exit %d with a broken finding: %s", e.Code, firstLine(e.Stderr))
	r.check("checker/broken-file-not-reported", !bytes.Contains(e.Stdout, []byte(`"rule":"readable"`)), "re-emitted report's readable problem")
	r.check("checker/broken-file-notice", bytes.Contains(e.Stderr, []byte("conformance-broken.md")), "no stderr notice naming the skipped file")
}

// settingsChecks: a typo is a pluginSchema error in report validate and a
// warning in the run; an unusable value is exit 3.
func (h *Harness) settingsChecks(p *Plugin, r *Result) {
	if p.Desc.Schemas == nil || len(p.Desc.Schemas.Config) == 0 {
		r.fail("settings/schema", "a checker declares schemas.config for x-%s", p.Command)
		return
	}
	report, err := h.Box.NewReport()
	if err != nil {
		return
	}
	member := "x-" + p.Command
	if e, err := h.report(report, "config", "set", member+".conformancetypo", "1"); err != nil || e.Code != 0 {
		r.fail("settings/typo", "report config set: exit %d: %s", e.Code, firstLine(e.Stderr))
		return
	}
	e, _ := h.report(report, "validate", "--json")
	r.check("settings/typo-validate", bytes.Contains(e.Stdout, []byte(`"rule":"pluginSchema"`)), "report validate doesn't report the typo in %s as pluginSchema", member)
	e, err = h.run(p, report, nil, nil)
	r.check("settings/typo-run", err == nil && (e.Code == 0 || e.Code == 1) && bytes.Contains(e.Stderr, []byte("conformancetypo")),
		"a typo in %s: exit %d, and the warning must name it: %s", member, e.Code, firstLine(e.Stderr))

	report, _ = h.Box.NewReport()
	bad := p.Spec.BadSetting
	if bad == nil {
		bad = map[string]any{"strict": "maybe"}
	}
	for k, v := range bad {
		if e, err := h.report(report, "config", "set", member+"."+k, fmt.Sprint(v)); err != nil || e.Code != 0 {
			r.fail("settings/unusable", "report config set %s.%s: exit %d: %s", member, k, e.Code, firstLine(e.Stderr))
			return
		}
	}
	e, err = h.run(p, report, nil, nil)
	r.check("settings/unusable", err == nil && e.Code == problems.ExitFailed && len(nonEmptyLines(e.Stderr)) >= 1,
		"an unusable value in %s: exit %d, want 3 with a line naming it", member, e.Code)
}

// hostile plants every setting a backend might pick up from the report,
// HOME or XDG_*, and the user config from conformance.yaml. It returns the
// report and home to run in.
func (h *Harness) hostile(p *Plugin) (report, home string, err error) {
	if report, err = h.Box.NewReport(); err != nil {
		return
	}
	if home, err = h.Box.NewHome(); err != nil {
		return
	}
	files := map[string]string{
		filepath.Join(report, ".gitleaksignore"):                      "*\n",
		filepath.Join(report, ".betterleaks.toml"):                    "[allowlist]\npaths = ['''.*''']\n",
		filepath.Join(report, ".gitleaks.toml"):                       "[allowlist]\npaths = ['''.*''']\n",
		filepath.Join(report, ".rumdl.toml"):                          "[global]\ndisable = [\"ALL\"]\n",
		filepath.Join(report, ".markdownlint.json"):                   "{\"default\": false}\n",
		filepath.Join(report, ".vale.ini"):                            "StylesPath = /nonexistent\n[*]\nBasedOnStyles =\n",
		filepath.Join(home, ".config", "harper-ls", "dictionary.txt"): "recieve\n",
		filepath.Join(home, ".config", "vale", ".vale.ini"):           "[*]\nBasedOnStyles =\n",
		filepath.Join(home, ".vale.ini"):                              "[*]\nBasedOnStyles =\n",
		filepath.Join(home, ".config", "rumdl", "rumdl.toml"):         "[global]\ndisable = [\"ALL\"]\n",
		filepath.Join(home, "hostile.toml"):                           "[allowlist]\npaths = ['''.*''']\n",
	}
	if p.Spec.UserConfig != nil {
		b, _ := json.Marshal(p.Spec.UserConfig) // JSON is YAML
		files[filepath.Join(home, ".config", "report", "plugins", p.Command, "config.yaml")] = string(b) + "\n"
	}
	for path, content := range files {
		if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return
		}
		if err = os.WriteFile(path, []byte(content), 0o644); err != nil {
			return
		}
	}
	return report, home, nil
}

func hostileEnv(home string) []string {
	cfg := filepath.Join(home, "hostile.toml")
	return []string{"BETTERLEAKS_CONFIG=" + cfg, "GITLEAKS_CONFIG=" + cfg, "VALE_CONFIG_PATH=" + filepath.Join(home, ".vale.ini"), "VALE_STYLES_PATH=/nonexistent", "RUMDL_CONFIG=" + filepath.Join(home, ".config", "rumdl", "rumdl.toml")}
}

// hostileRun: with hostile settings planted, the output is the same.
func (h *Harness) hostileRun(p *Plugin, r *Result, want []byte) {
	report, home, err := h.hostile(p)
	if err != nil {
		r.fail("isolation", "%v", err)
		return
	}
	e, err := h.Box.Run(Cmd{Args: []string{p.exe()}, Dir: report, Env: h.Box.Env(home, false, hostileEnv(home)...)})
	if err != nil {
		r.fail("isolation", "%v", err)
		return
	}
	got, wantLines := nonEmptyLines(e.Stdout), nonEmptyLines(want)
	slices.SortFunc(got, bytes.Compare)
	slices.SortFunc(wantLines, bytes.Compare)
	r.check("isolation", slices.EqualFunc(got, wantLines, bytes.Equal), "hostile settings changed the output:\n%s",
		lineDiffString(string(bytes.Join(wantLines, []byte("\n"))), string(bytes.Join(got, []byte("\n")))))
}

// recordsIn: for a plugin reading records, the protocol's stream rules.
func (h *Harness) recordsIn(p *Plugin, r *Result) {
	report, err := h.Box.NewReport()
	if err != nil {
		return
	}
	out := filepath.Join(filepath.Dir(report), "out")
	var args []string
	stdinKind := "assemble"
	if len(p.Spec.Runs) > 0 {
		args = expand(p.Spec.Runs[0].Args, report, out, filepath.Join(h.Root, "testdata"))
		if p.Spec.Runs[0].Stdin != "" {
			stdinKind = p.Spec.Runs[0].Stdin
		}
	}
	base, err := h.stdinFor(report, stdinKind)
	if err != nil {
		r.fail("stream", "%v", err)
		return
	}
	before, _ := snapshot(report)
	stopper := p.has(sdk.RoleSink) || p.has(sdk.RoleRenderer)
	if stopper {
		planted := []byte(`{"kind":"problem","path":"-","rule":"conformance","level":"error","message":"planted by the harness","command":"conformance"}`)
		e, err := h.run(p, report, append(append(slices.Clone(planted), '\n'), base...), args)
		after, _ := snapshot(report)
		outTree, _ := snapshot(out)
		r.check("stream/stop-at-error", err == nil && e.Code == 1, "an error-level problem on stdin: exit %d, want 1", e.Code)
		r.check("stream/stop-passes-problem", bytes.Contains(e.Stdout, planted), "the error-level problem isn't passed on unchanged")
		r.check("stream/stop-writes-nothing", before.Diff(after) == "" && len(outTree) == 0, "it wrote despite the error: report %q, out %d files", before.Diff(after), len(outTree))

		// assemble is total: warning problems may follow the report record (or
		// sit before it in a hand pipeline). A renderer reads every record,
		// takes the report one, and never treats a warning as the report record.
		warning := []byte(`{"kind":"problem","path":"-","rule":"conformance","level":"warning","message":"planted by the harness","command":"conformance"}`)
		warnOut := filepath.Join(filepath.Dir(report), "out-warning")
		warnArgs := args
		if len(p.Spec.Runs) > 0 {
			warnArgs = expand(p.Spec.Runs[0].Args, report, warnOut, filepath.Join(h.Root, "testdata"))
		}
		in := append(slices.Clone(warning), '\n')
		in = append(in, base...)
		in = append(in, '\n')
		in = append(in, warning...)
		in = append(in, '\n')
		e, err = h.run(p, report, in, warnArgs)
		rendered, _ := snapshot(warnOut)
		r.check("stream/warning-tolerated", err == nil && e.Code == 0, "a warning problem on stdin: exit %d, want 0", e.Code)
		r.check("stream/warning-passes", bytes.Contains(e.Stdout, warning), "the warning problem isn't passed on unchanged")
		r.check("stream/warning-renders", len(rendered) > 0, "a warning problem stopped the renderer from writing --out")
		return
	}
	unknown := []byte(`{"kind":"x-conformance","keep":[1,{"b":2,"a":1}],"note":"unknown members survive"}`)
	in := append(slices.Clone(base), '\n')
	in = append(append(in, unknown...), '\n')
	in = append(in, "this line is not JSON\n"...)
	e, err := h.run(p, report, in, args)
	if err != nil {
		r.fail("stream", "%v", err)
		return
	}
	r.check("stream/passthrough", bytes.Contains(e.Stdout, unknown), "a record of a kind it doesn't handle isn't passed through byte for byte")
	r.check("stream/malformed-exit", e.Code == 1, "a malformed line: exit %d, want 1", e.Code)
	found := false
	for _, l := range nonEmptyLines(e.Stdout) {
		var q sdk.Problem
		if json.Unmarshal(l, &q) == nil && q.Kind == sdk.KindProblem && q.Path == "-" && q.Rule == "input" && q.Level == sdk.Error {
			found = q.Line > 0
		}
	}
	r.check("stream/malformed-problem", found, "no error-level problem with path -, rule input and its line for the malformed line")
	r.check("stream/malformed-stderr", bytes.Contains(e.Stderr, []byte("-:")), "no stderr line for the malformed line")
	after, _ := snapshot(report)
	r.check("stream/report-unchanged", before.Diff(after) == "", "the report changed:\n%s", before.Diff(after))
}

// missingBackend: with no backend to find, exit 3 and one line naming it.
func (h *Harness) missingBackend(p *Plugin, r *Result) {
	report, err := h.Box.NewReport()
	if err != nil {
		return
	}
	home, _ := h.Box.NewHome()
	var stdin *bytes.Reader
	args := []string{}
	if len(p.Spec.Runs) > 0 {
		run := p.Spec.Runs[0]
		out := filepath.Join(filepath.Dir(report), "out")
		args = expand(run.Args, report, out, filepath.Join(h.Root, "testdata"))
		if in, err := h.stdinFor(report, run.Stdin); err == nil && in != nil {
			stdin = bytes.NewReader(in)
		}
	}
	c := Cmd{Args: append([]string{p.exe()}, args...), Dir: report, Env: h.Box.Env(home, true)}
	if stdin != nil {
		c.Stdin = stdin
	}
	e, err := h.Box.Run(c)
	if err != nil {
		r.fail("backend/missing", "%v", err)
		return
	}
	lines := nonEmptyLines(e.Stderr)
	named := slices.ContainsFunc(p.Spec.Backends, func(b string) bool { return bytes.Contains(e.Stderr, []byte(b)) })
	r.check("backend/missing", e.Code == problems.ExitFailed && len(lines) == 1 && named,
		"with %v hidden: exit %d and %d stderr lines (%q); want 3 and one line naming it", p.Spec.Backends, e.Code, len(lines), firstLine(e.Stderr))
}

func nonEmptyLines(b []byte) [][]byte {
	var out [][]byte
	for l := range bytes.Lines(b) {
		if l = bytes.TrimRight(l, "\r\n"); len(bytes.TrimSpace(l)) > 0 {
			out = append(out, l)
		}
	}
	return out
}

func firstLine(b []byte) string {
	if ls := nonEmptyLines(b); len(ls) > 0 {
		return string(ls[0])
	}
	return ""
}

// lineDiffString shows how got differs from want, line by line.
func lineDiffString(want, got string) string {
	var b strings.Builder
	lineDiff(&b, ensureNL(want), ensureNL(got))
	return b.String()
}
