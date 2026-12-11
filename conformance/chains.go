package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Names report-tui v0.3.0 keeps for itself (docs/config.md): its built-in
// chains and its palette actions. A shipped chain with one of these names
// would replace or shadow them. Update with the report-tui version.
var rptTUIReserved = []string{
	// built-in chains
	"edit", "new-finding", "set-severity", "remove-finding", "new-page", "remove-page",
	"add-scope", "remove-scope", "add-evidence", "prune-evidence",
	// palette actions
	"check", "validate", "theme", "reload-config", "clear-history", "export-transcript", "fix-keys", "plugin-settings",
}

// The keys report-tui v0.3.0 reads in a chain and a parameter.
var (
	chainKeys = []string{"description", "key", "params", "needs", "ephemeral", "display", "takeover", "notify", "steps"}
	paramKeys = []string{"kind", "glob", "options", "default", "optional", "remember"}
	needs     = []string{"finding", "problem", "page", "any"}
	kinds     = []string{"text", "file", "scope", "choice", "flag"}
	nameRE    = regexp.MustCompile(`^[a-z0-9-]+$`)
	paramRE   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// rptCallRE finds the commands a step calls: report <command>.
	rptCallRE = regexp.MustCompile(`(?:^|[\s|;&(])report\s+([a-z][a-z0-9-]*)`)
)

// ChainRun is one test of a chain in chains/conformance.yaml: the variables
// report-tui would set (selection and parameters) and the exit expected.
type ChainRun struct {
	// Name tells a chain's runs apart; the golden file is
	// testdata/expect/chain-<chain>[-<name>].txt.
	Name string            `yaml:"name"`
	Env  map[string]string `yaml:"env"`
	// Setup lines run in the fixture copy before the chain, unrecorded,
	// e.g. to clear the planted problems so a gate passes.
	Setup []string `yaml:"setup"`
	Exit  int      `yaml:"exit"`
	// Golden, when set, compares the run with its golden file.
	Golden bool `yaml:"golden"`
}

// ChainRuns is one run (a map) or several (a list).
type ChainRuns []ChainRun

func (c *ChainRuns) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.SequenceNode {
		return n.Decode((*[]ChainRun)(c))
	}
	var one ChainRun
	if err := n.Decode(&one); err != nil {
		return err
	}
	*c = ChainRuns{one}
	return nil
}

// checkChains checks chains/report-plugins.yaml against what report-tui reads,
// then runs each chain's steps as report-tui would, in a fixture copy.
func (h *Harness) checkChains() *Result {
	r := &Result{Plugin: "chains"}
	path := filepath.Join(h.Chains, "report-plugins.yaml")
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		r.skip("chains", "no "+path+" yet")
		return r
	}
	var file map[string]yaml.Node
	if err := yaml.Unmarshal(b, &file); !r.check("chains/yaml", err == nil, "%v", err) {
		return r
	}
	for k := range file {
		r.check("chains/top-level", k == "chains" || k == "format" || k == "requires",
			"only chains:, format: and requires: belong in a chains.d file, not %q", k)
	}
	format, hasFormat := file["format"]
	r.check("chains/format", hasFormat && format.Value == "1",
		"a pack must declare format: 1")
	var requires map[string]string
	if node, ok := file["requires"]; !r.check("chains/requires", ok, "a pack must declare requires.report_tui") {
		// no requires member: the next check is the useful failure
	} else if err := node.Decode(&requires); !r.check("chains/requires", err == nil, "requires: %v", err) {
		requires = nil
	}
	for k := range requires {
		r.check("chains/requires-key", k == "report_tui", "unknown requires member %q", k)
	}
	r.check("chains/requires-report-tui", requires["report_tui"] != "",
		"requires.report_tui is required, for example \">=0.3.0 <1.0.0\"")
	var doc struct {
		Chains yaml.Node `yaml:"chains"`
	}
	yaml.Unmarshal(b, &doc)
	if !r.check("chains/map", doc.Chains.Kind == yaml.MappingNode, "chains: must be a map") {
		return r
	}
	taken := h.commandNames(r)
	type chain struct {
		name  string
		steps []step
	}
	var chains []chain
	for i := 0; i+1 < len(doc.Chains.Content); i += 2 {
		name, node := doc.Chains.Content[i].Value, doc.Chains.Content[i+1]
		at := "chains/" + name
		r.check(at+"/name", nameRE.MatchString(name), "a name is lowercase letters, digits and hyphens")
		r.check(at+"/name-free", !slices.Contains(taken, name) && !slices.Contains(rptTUIReserved, name),
			"%s is an report command or plugin, or an report-tui built-in chain or action", name)
		var c map[string]any
		if err := node.Decode(&c); !r.check(at+"/map", err == nil, "%v", err) {
			continue
		}
		for k := range c {
			r.check(at+"/keys", slices.Contains(chainKeys, k), "unknown key %q", k)
		}
		_, hasKey := c["key"]
		r.check(at+"/no-hotkey", !hasKey, "shipped chains bind no key; users bind one in config.yaml")
		if n, ok := c["needs"]; ok {
			r.check(at+"/needs", slices.Contains(needs, fmt.Sprint(n)), "needs %v isn't one of %v", n, needs)
		}
		if ps, ok := c["params"].(map[string]any); ok {
			for pname, pv := range ps {
				r.check(at+"/param-name", paramRE.MatchString(pname), "param %q", pname)
				pm, _ := pv.(map[string]any)
				for k := range pm {
					r.check(at+"/param-keys", slices.Contains(paramKeys, k), "param %s: unknown key %q", pname, k)
				}
				r.check(at+"/param-kind", slices.Contains(kinds, fmt.Sprint(pm["kind"])), "param %s: kind %v", pname, pm["kind"])
			}
		}
		steps, err := parseSteps(c["steps"])
		if !r.check(at+"/steps", err == nil, "%v", err) {
			continue
		}
		// A missing plugin would pass a step with allow_failure unnoticed.
		for _, s := range steps {
			for _, m := range rptCallRE.FindAllStringSubmatch(s.Run, -1) {
				r.check(at+"/commands", slices.Contains(taken, m[1]), "report %s isn't a command or installed plugin", m[1])
			}
		}
		chains = append(chains, chain{name, steps})
	}

	var runs map[string]ChainRuns
	cb, err := os.ReadFile(filepath.Join(h.Chains, "conformance.yaml"))
	if err == nil {
		dec := yaml.NewDecoder(bytes.NewReader(cb))
		dec.KnownFields(true)
		if err := dec.Decode(&runs); err != nil {
			r.fail("chains/conformance.yaml", "%v", err)
			return r
		}
	}
	for _, c := range chains {
		list, ok := runs[c.name]
		if !r.check("chains/"+c.name+"/tested", ok && len(list) > 0, "no entry in chains/conformance.yaml") {
			continue
		}
		for _, run := range list {
			h.runChain(r, c.name, c.steps, run)
		}
	}
	return r
}

type step struct {
	Run          string
	AllowFailure bool
}

func parseSteps(v any) ([]step, error) {
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return nil, fmt.Errorf("steps is required: a list of shell lines")
	}
	var out []step
	for i, s := range list {
		switch t := s.(type) {
		case string:
			out = append(out, step{Run: t})
		case map[string]any:
			run, _ := t["run"].(string)
			if run == "" {
				return nil, fmt.Errorf("step %d needs run", i+1)
			}
			af, _ := t["allow_failure"].(bool)
			for k := range t {
				if k != "run" && k != "allow_failure" {
					return nil, fmt.Errorf("step %d: unknown key %q", i+1, k)
				}
			}
			out = append(out, step{Run: run, AllowFailure: af})
		default:
			return nil, fmt.Errorf("step %d isn't a line or {run, allow_failure}", i+1)
		}
	}
	return out, nil
}

// commandNames are every command report help knows, built-in or plugin.
func (h *Harness) commandNames(r *Result) []string {
	report, err := h.Box.NewReport()
	if err != nil {
		return nil
	}
	e, err := h.report(report, "help", "--all", "--json")
	if err != nil || e.Code != 0 {
		r.fail("chains/report-help", "report help --all --json: exit %d", e.Code)
		return nil
	}
	var names []string
	for _, l := range nonEmptyLines(e.Stdout) {
		var c struct{ Name string }
		if json.Unmarshal(l, &c) == nil {
			names = append(names, c.Name)
		}
	}
	return names
}

// runChain runs the steps as report-tui does: bash -o pipefail -c, one after
// another in the report folder, stopping at the first failure unless the
// step allows it.
func (h *Harness) runChain(r *Result, name string, steps []step, run ChainRun) {
	id := name
	if run.Name != "" {
		id += "-" + run.Name
	}
	at := "chains/" + id + "/run"
	report, err := h.Box.NewReport()
	if err != nil {
		r.fail(at, "%v", err)
		return
	}
	home, _ := h.Box.NewHome()
	tmp, _ := os.MkdirTemp(h.Box.Dir, "run-tmp-")
	env := h.Box.Env(home, false, "REPORT_REPORT_DIR="+report, "RUN_TMP="+tmp)
	for k, v := range run.Env {
		env = append(env, k+"="+strings.NewReplacer("$REPORT", report, "$RUN_TMP", tmp, "$TESTDATA", filepath.Join(h.Root, "testdata")).Replace(v))
	}
	for i, s := range run.Setup {
		e, err := h.Box.Run(Cmd{Args: []string{"/bin/bash", "-o", "pipefail", "-c", s}, Dir: report, Env: env})
		if err != nil || e.Code != 0 {
			r.fail(at+"/setup", "setup %d (%s): %v %s", i+1, s, err, firstLine(e.Stderr))
			return
		}
	}
	before, _ := snapshot(report)
	var all Exec
	code := 0
	for i, s := range steps {
		e, err := h.Box.Run(Cmd{Args: []string{"/bin/bash", "-o", "pipefail", "-c", s.Run}, Dir: report, Env: env})
		if err != nil {
			r.fail(at, "step %d: %v", i+1, err)
			return
		}
		fmt.Fprintf(bytesWriter{&all.Stdout}, "── step %d/%d: %s\n", i+1, len(steps), s.Run)
		all.Stdout = append(all.Stdout, e.Stdout...)
		// The shared trust warning is report's, not the chain's output. It
		// would otherwise change every golden whenever the wording moved.
		for line := range strings.Lines(string(e.Stderr)) {
			if strings.HasPrefix(line, "report: warning: ") && strings.Contains(line, "trusted code") {
				continue
			}
			all.Stderr = append(all.Stderr, []byte(line)...)
		}
		if e.Code != 0 && !s.AllowFailure {
			code = e.Code
			break
		}
	}
	all.Code = code
	r.check(at+"/exit", code == run.Exit, "exit %d, want %d: %s", code, run.Exit, firstLine(all.Stderr))
	if !run.Golden {
		return
	}
	after, _ := snapshot(report)
	tmpTree, _ := snapshot(tmp)
	got := golden(all, false, before.Diff(after), Tree{}.Diff(tmpTree), map[string]string{report: "$REPORT", tmp: "$RUN_TMP", h.Box.Dir: "$SANDBOX"})
	path := filepath.Join(h.Expect, "chain-"+id+".txt")
	if h.Update {
		os.WriteFile(path, []byte(got), 0o644)
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		r.fail(at+"/golden", "no golden file (run with -update)")
		return
	}
	r.check(at+"/golden", string(want) == got, "differs from %s:\n%s", path, lineDiffString(string(want), got))
}

type bytesWriter struct{ b *[]byte }

func (w bytesWriter) Write(p []byte) (int, error) {
	*w.b = append(*w.b, p...)
	return len(p), nil
}
