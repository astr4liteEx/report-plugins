// Command rpt-lint lints a report's findings and pages as Markdown with
// rumdl, and reports each lint problem as a warning: `rpt lint [<id>...]`.
// `rpt lint --diff` prints the fixes rumdl would make, for the user to apply
// in an editor; it never changes a file.
package main

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/astr4liteEx/rpt/sdk"

	rptplugins "github.com/astr4liteEx/rpt-plugins"
	"github.com/astr4liteEx/rpt-plugins/internal/backend"
	"github.com/astr4liteEx/rpt-plugins/internal/problems"
	"github.com/astr4liteEx/rpt-plugins/internal/rptcli"
	"github.com/astr4liteEx/rpt-plugins/internal/settings"
)

const command = "lint"

//go:embed describe.json
var describeJSON []byte

// config is x-lint.
type config struct {
	settings.Checker `json:",inline"`
	// Options are rumdl's per-rule options, by rule: {MD007: {indent: 4}}.
	Options map[string]map[string]any `json:"options,omitzero"`
}

func description() sdk.Description {
	var d sdk.Description
	if err := json.Unmarshal(describeJSON, &d); err != nil {
		panic(err)
	}
	d.Version = rptplugins.Pins().Repo
	return d
}

func main() {
	d := description()
	sdk.Main(sdk.Plugin{Description: d, Run: func(args []string, _ io.Reader, stdout, stderr io.Writer) int {
		return run(context.Background(), d, args, stdout, stderr)
	}})
}

// file is one finding or page to lint.
type file struct {
	id, abs, rel, rev string
	lines             []string // read when a problem needs them
}

func run(ctx context.Context, d sdk.Description, args []string, stdout, stderr io.Writer) int {
	out := problems.New(command, stdout, stderr)
	var ids []string
	strict, diff := false, false
	for _, a := range args {
		switch {
		case a == "--strict":
			strict = true
		case a == "--diff":
			diff = true
		case strings.HasPrefix(a, "-"):
			out.Notice("unknown flag %s\nusage: %s", a, d.Usage)
			return problems.ExitUsage
		default:
			ids = append(ids, a)
		}
	}

	var cfg config
	loaded, err := settings.Load(ctx, command, d.Schemas.Config, &cfg)
	if err != nil {
		return out.Fail("%v", err)
	}
	for _, w := range loaded.Warnings {
		out.Notice("%s", w)
	}
	out.Strict = strict || cfg.Strict

	rumdl, err := backend.Find("rumdl")
	if err != nil {
		return out.Fail("%v", err)
	}
	if w := rumdl.CheckVersion(ctx, "--version"); w != "" {
		out.Notice("%s", w)
	}

	root, err := rptcli.Root(ctx)
	if err != nil {
		return out.Fail("%v", err)
	}
	items, err := rptcli.Read(ctx, ids...)
	if err != nil {
		return out.Fail("%v", err)
	}
	for _, p := range items.Skipped {
		out.Notice("skipped %s: rpt can't read it (rpt validate reports it)", p.Path)
	}
	for _, p := range items.Missing {
		out.Pass(p)
	}
	var files []*file
	for _, f := range items.Findings {
		files = append(files, &file{id: f.ID, abs: f.Lines.File, rev: f.Rev})
	}
	for _, p := range items.Pages {
		files = append(files, &file{id: p.ID, abs: p.Lines.File, rev: p.Rev})
	}
	byPath := map[string]*file{}
	var paths []string
	for _, f := range files {
		f.rel = rptcli.Rel(root, f.abs)
		byPath[f.abs] = f
		if real, err := filepath.EvalSymlinks(f.abs); err == nil {
			byPath[real] = f
		}
		paths = append(paths, f.abs)
	}
	if len(files) == 0 {
		return out.Flush()
	}

	toml, err := rumdlConfig(loaded, cfg)
	if err != nil {
		return out.Fail("%v", err)
	}
	rargs := slices.Clone(rumdlArgs)
	if diff {
		rargs = append(rargs, "--diff")
	} else {
		rargs = append(rargs, "--output-format", "json-lines")
	}
	res, err := rumdl.Run(ctx, backend.Opts{
		Args: append(append(rargs, "--"), paths...),
		Stage: func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "rumdl.toml"), []byte(toml), 0o600)
		},
	})
	if err != nil {
		return out.Fail("%v", err)
	}
	if bad := configProblem(loaded, res.Stderr); bad != nil {
		return out.Fail("%v", bad)
	}
	if res.Code > 1 {
		return out.Fail("rumdl failed (exit %d): %s", res.Code, firstLine(res.Stderr))
	}

	if diff {
		return printDiff(out, stdout, res.Stdout, byPath)
	}

	hits, err := parseHits(res.Stdout)
	if err != nil {
		return out.Fail("%v", err)
	}
	var found []sdk.Problem
	for _, h := range hits {
		f := byPath[filepath.Clean(h.File)]
		if f == nil {
			return out.Fail("rumdl reported %s, which rpt-lint didn't ask about", h.File)
		}
		p := sdk.Problem{
			Path: f.rel, Line: h.Line, Rule: command + "/" + ruleID(h.Rule),
			Level: sdk.Warning, Message: h.Message, Rev: f.rev,
		}
		if h.Line > 0 {
			p.Column = problems.ByteColumn(f.line(h.Line), h.Column)
		}
		found = append(found, p)
	}
	loaded.Levels(found)
	rels := map[string]*file{}
	for _, f := range files {
		rels[f.rel] = f
	}
	kept, sum := cfg.Filter(command, found, settings.Context{
		ID: func(path string) string {
			if f := rels[path]; f != nil {
				return f.id
			}
			return ""
		},
		Span: func(p sdk.Problem) string {
			if f := rels[p.Path]; f != nil {
				return f.line(p.Line)
			}
			return ""
		},
	})
	for _, p := range kept {
		out.Add(p)
	}
	for _, p := range loaded.Unused(sum) {
		out.Add(p)
	}
	if n := sum.Notice(); n != "" {
		out.Notice("%s", n)
	}
	return out.Flush()
}

// line is the file's nth line (1-based), or "" when it has none.
func (f *file) line(n int) string {
	if f.lines == nil {
		b, err := os.ReadFile(f.abs)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return ""
		}
		f.lines = strings.Split(string(b), "\n")
	}
	if n < 1 || n > len(f.lines) {
		return ""
	}
	return strings.TrimSuffix(f.lines[n-1], "\r")
}

// printDiff writes rumdl's proposed fixes as one unified diff, with paths
// relative to the report root as a/ and b/, in path order.
func printDiff(out *problems.Out, stdout io.Writer, rumdlOut []byte, byPath map[string]*file) int {
	blocks := diffBlocks(rumdlOut)
	type block struct {
		rel   string
		lines []string
	}
	var all []block
	for p, lines := range blocks {
		f := byPath[filepath.Clean(p)]
		if f == nil {
			return out.Fail("rumdl proposed a fix to %s, which rpt-lint didn't ask about", p)
		}
		all = append(all, block{f.rel, lines})
	}
	slices.SortFunc(all, func(a, b block) int { return strings.Compare(a.rel, b.rel) })
	for _, b := range all {
		fmt.Fprintf(stdout, "--- a/%s\n+++ b/%s\n%s\n", b.rel, b.rel, strings.Join(b.lines, "\n"))
	}
	if len(all) == 0 {
		out.Notice("no fixes to propose")
	}
	return problems.ExitOK
}

func firstLine(b []byte) string {
	for l := range strings.Lines(string(b)) {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return "no output"
}
