// Command rpt-lint lints a report's findings and pages as Markdown with
// rumdl, and reports each lint problem as a warning: `rpt lint [<id>...]`.
// `rpt lint --diff` prints the fixes rumdl would make, for the user to apply
// in an editor; it never changes a file. The linting is the themis tool's
// (themis lint); this plugin reads the report through rpt and applies
// x-lint.
package main

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"io"
	"strings"

	"github.com/astr4liteEx/rpt/sdk"

	"github.com/astr4liteEx/themis/backend"
	"github.com/astr4liteEx/themis/lint"

	rptplugins "github.com/astr4liteEx/rpt-plugins"
	"github.com/astr4liteEx/rpt-plugins/internal/checker"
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

	rumdl, err := backend.Find(lint.Backend)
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
	docs, err := checker.Docs(out, root, items, checker.Opts{ShowLines: true})
	if err != nil {
		return out.Fail("%v", err)
	}
	if len(docs) == 0 {
		return out.Flush()
	}
	opts := lint.Options{Disable: cfg.Disable, Enable: cfg.Enable, Options: cfg.Options}

	if diff {
		ds, err := lint.Diff(ctx, rumdl, docs, opts)
		if err != nil {
			return checker.Fail(out, loaded, err)
		}
		for _, d := range ds {
			fmt.Fprintf(stdout, "--- a/%s\n+++ b/%s\n%s\n", d.Path, d.Path, strings.Join(d.Lines, "\n"))
		}
		if len(ds) == 0 {
			out.Notice("no fixes to propose")
		}
		return problems.ExitOK
	}

	found, err := lint.Check(ctx, rumdl, docs, opts)
	if err != nil {
		return checker.Fail(out, loaded, err)
	}
	checker.Prefix(command, found)
	return checker.Report(out, loaded, cfg.Checker, command, found, checker.Context(docs, true))
}
