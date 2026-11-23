// Command rpt-style checks wording and house style in a report's findings
// and pages with Vale, and reports each alert: `rpt style [<id>...] [--all]
// [--strict]`. The shipped rpt style is on by default; a team adds its own
// Vale styles under ~/.config/rpt/plugins/style/styles/ and picks them with
// x-style.styles. It checks body prose, headings, the title and captions,
// never code or other frontmatter keys, and has no spelling rules (rpt-spag
// owns spelling). The checking is the checks tool's (checks style); this
// plugin reads the report through rpt and applies x-style.
package main

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"io"
	"path/filepath"
	"strings"

	"github.com/astr4liteEx/rpt/sdk"

	"github.com/astr4liteEx/checks/backend"
	"github.com/astr4liteEx/checks/style"

	rptplugins "github.com/astr4liteEx/rpt-plugins"
	"github.com/astr4liteEx/rpt-plugins/internal/checker"
	"github.com/astr4liteEx/rpt-plugins/internal/problems"
	"github.com/astr4liteEx/rpt-plugins/internal/rptcli"
	"github.com/astr4liteEx/rpt-plugins/internal/settings"
)

const command = "style"

//go:embed describe.json
var describeJSON []byte

// config is x-style.
type config struct {
	settings.Checker `json:",inline"`
	Styles           []string `json:"styles,omitzero"`
	Suggestions      bool     `json:"suggestions,omitzero"`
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

const shippedStyle = style.Shipped

// userStyles is where a user's or team's Vale style folders live:
// $XDG_CONFIG_HOME/rpt/plugins/style/styles/<Name>/.
func userStyles() string {
	return filepath.Join(filepath.Dir(settings.UserFile(command)), "styles")
}

func run(ctx context.Context, d sdk.Description, args []string, stdout, stderr io.Writer) int {
	out := problems.New(command, stdout, stderr)
	var ids []string
	strict, all := false, false
	for _, a := range args {
		switch {
		case a == "--strict":
			strict = true
		case a == "--all":
			all = true
		case strings.HasPrefix(a, "-"):
			out.Notice("unknown flag %s\nusage: %s", a, d.Usage)
			return problems.ExitUsage
		default:
			ids = append(ids, a)
		}
	}

	cfg := config{Styles: []string{shippedStyle}}
	loaded, err := settings.Load(ctx, command, d.Schemas.Config, &cfg)
	if err != nil {
		return out.Fail("%v", err)
	}
	for _, w := range loaded.Warnings {
		out.Notice("%s", w)
	}
	out.Strict = strict || cfg.Strict
	opts := style.Options{
		Styles: cfg.Styles, Dir: userStyles(),
		Disable: cfg.Disable, Enable: cfg.Enable,
		Suggestions: all || cfg.Suggestions,
	}
	notice, err := style.CheckStyles(opts)
	if err != nil {
		return checker.Fail(out, loaded, err)
	}
	if notice != "" {
		out.Notice("%s", notice)
	}

	vale, err := backend.Find(style.Backend)
	if err != nil {
		return out.Fail("%v", err)
	}
	if w := vale.CheckVersion(ctx, "--version"); w != "" {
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
	docs, err := checker.Docs(out, root, items, checker.Opts{ShowLines: true, MarkdownOnly: true})
	if err != nil {
		return out.Fail("%v", err)
	}
	// With no documents, Check still stages the styles, so a typo in a
	// rule name shows.
	found, err := style.Check(ctx, vale, docs, opts)
	if err != nil {
		return checker.Fail(out, loaded, err)
	}
	checker.Prefix(command, found)
	return checker.Report(out, loaded, cfg.Checker, command, found, checker.Context(docs, false))
}
