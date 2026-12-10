// Command conformance holds every plugin in plugins/ to report's protocol and
// this repo's rules, against the fixture in testdata/report and the pinned
// report. Run from the repo root:
//
//	go run ./conformance [-update] [-v] [-report path] [command...]
//
// It builds each plugins/report-<command> that has a conformance.yaml, runs it
// in a sandbox (throwaway HOME, XDG_* and cache; only the plugins, report and
// the pinned backends to find), and checks what applies to its roles. Then
// it checks chains/report-plugins.yaml. -update rewrites the golden files in
// testdata/expect instead of comparing them; review the diff.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/astr4liteEx/report/sdk"

	reportplugins "github.com/astr4liteEx/report-plugins"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("conformance", flag.ContinueOnError)
	fs.SetOutput(stderr)
	update := fs.Bool("update", false, "rewrite the golden files instead of comparing")
	verbose := fs.Bool("v", false, "list every check, not only failures")
	rptFlag := fs.String("report", "", "the report to test against (default $REPORT_BIN, then .cache/bin/report, then PATH)")
	root := fs.String("root", ".", "the repo root")
	pluginsDir := fs.String("plugins", "plugins", "where the plugins are, relative to the root")
	expect := fs.String("expect", "testdata/expect", "where the golden files are, relative to the root")
	chains := fs.String("chains", "chains", "where report-plugins.yaml and its conformance.yaml are, relative to the root")
	noChains := fs.Bool("no-chains", false, "skip the chains check")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	abs, err := filepath.Abs(*root)
	if err != nil {
		fmt.Fprintln(stderr, "conformance:", err)
		return 2
	}
	h, cleanup, err := setup(abs, *rptFlag, *update)
	if err != nil {
		fmt.Fprintln(stderr, "conformance:", err)
		return 3
	}
	defer cleanup()
	h.Expect = filepath.Join(abs, *expect)
	h.Chains = filepath.Join(abs, *chains)

	plugins, err := build(h, filepath.Join(abs, *pluginsDir), fs.Args())
	if err != nil {
		fmt.Fprintln(stderr, "conformance:", err)
		return 3
	}
	var results []*Result
	for _, p := range plugins {
		results = append(results, h.Check(p))
	}
	if !*noChains {
		results = append(results, h.checkChains())
	}
	failed := report(stdout, results, *verbose)
	if *update {
		fmt.Fprintln(stdout, "golden files rewritten in testdata/expect; review the diff")
	}
	if failed {
		return 1
	}
	return 0
}

// setup finds the pinned report and makes the sandbox.
func setup(root, rptPath string, update bool) (*Harness, func(), error) {
	pins := reportplugins.Pins()
	report, info, err := findRpt(root, rptPath)
	if err != nil {
		return nil, nil, err
	}
	if info.Version != pins.Report {
		fmt.Fprintf(os.Stderr, "conformance: warning: %s is report %s; the pin is %s\n", report, info.Version, pins.Report)
	}
	dir, err := os.MkdirTemp("", "report-conformance-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { os.RemoveAll(dir) }
	box, err := newSandbox(dir, report, filepath.Join(root, "testdata", "report"))
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	schemas, err := loadSchemas(root)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return &Harness{Root: root, Box: box, Schemas: schemas, Version: info, Repo: pins.Repo, Update: update}, cleanup, nil
}

// findRpt: the flag, $REPORT_BIN, .cache/bin/report, then PATH; it must write
// record schema 3 and read format 2.
func findRpt(root, flagPath string) (string, sdk.VersionInfo, error) {
	var tried []string
	for _, c := range []string{flagPath, os.Getenv("REPORT_BIN"), filepath.Join(root, ".cache", "bin", "report"), "report"} {
		if c == "" {
			continue
		}
		p, err := exec.LookPath(c)
		if err != nil {
			continue
		}
		p, _ = filepath.Abs(p)
		out, err := exec.Command(p, "version", "--json").Output()
		var v sdk.VersionInfo
		if err == nil && json.Unmarshal(bytes.TrimSpace(out), &v) == nil && v.SchemaVersions["report"] == 3 && v.Format == 2 {
			return p, v, nil
		}
		tried = append(tried, p)
	}
	return "", sdk.VersionInfo{}, fmt.Errorf("no report advertising report schema 3 and format 2 (run scripts/check.sh, or pass -report); tried %v", tried)
}

// build compiles each plugin with a conformance.yaml (only those named,
// when any are) into the sandbox's bin.
func build(h *Harness, dir string, only []string) ([]*Plugin, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var out []*Plugin
	for _, e := range entries {
		cmd, ok := strings.CutPrefix(e.Name(), "report-")
		if !e.IsDir() || !ok || (len(only) > 0 && !slices.Contains(only, cmd)) {
			continue
		}
		pdir := filepath.Join(dir, e.Name())
		spec, err := loadSpec(filepath.Join(pdir, "conformance.yaml"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		b := exec.Command("go", "build", "-o", filepath.Join(h.Box.Bin, e.Name()), ".")
		b.Dir = pdir
		if msg, err := b.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("building %s: %v\n%s", e.Name(), err, msg)
		}
		out = append(out, &Plugin{Command: cmd, Dir: pdir, Spec: spec})
	}
	for _, name := range only {
		if !slices.ContainsFunc(out, func(p *Plugin) bool { return p.Command == name }) {
			return nil, fmt.Errorf("no plugins/report-%s/conformance.yaml", name)
		}
	}
	return out, nil
}

// report prints the results and says whether anything failed.
func report(w io.Writer, results []*Result, verbose bool) bool {
	failed := false
	for _, r := range results {
		status := "ok"
		if len(r.Failed) > 0 {
			status, failed = "FAIL", true
		}
		fmt.Fprintf(w, "%-4s %s: %d passed, %d failed, %d skipped\n", status, r.Plugin, len(r.Passed), len(r.Failed), len(r.Skipped))
		if verbose {
			for _, p := range slices.Compact(slices.Clone(r.Passed)) {
				fmt.Fprintf(w, "       ok    %s\n", p)
			}
		}
		for _, s := range r.Skipped {
			fmt.Fprintf(w, "       skip  %s\n", s)
		}
		for _, f := range r.Failed {
			fmt.Fprintf(w, "       FAIL  %s\n", strings.ReplaceAll(f, "\n", "\n             "))
		}
	}
	if len(results) == 0 {
		fmt.Fprintln(w, "no plugins with a conformance.yaml")
	}
	return failed
}
