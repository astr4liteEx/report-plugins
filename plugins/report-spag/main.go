// Command report-spag checks spelling and grammar in a report's findings and
// pages with Harper, and reports each lint as a warning:
// `report spag [<id>...] [--dialect gb|us|au|ca|in] [--word <w>]... [--words <file>] [--strict]`.
//
// It checks the prose a reader sees: every section and heading, the title,
// and image captions. Frontmatter values other than the title, and code,
// are skipped. The checking is the prosecheck tool's (prosecheck spell); this
// plugin reads the report, its titles and captions through report and applies
// x-spag.
package main

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/astr4liteEx/report/sdk"

	"github.com/astr4liteEx/prosecheck/backend"
	"github.com/astr4liteEx/prosecheck/spell"

	reportplugins "github.com/astr4liteEx/report-plugins"
	"github.com/astr4liteEx/report-plugins/internal/checker"
	"github.com/astr4liteEx/report-plugins/internal/problems"
	"github.com/astr4liteEx/report-plugins/internal/reportcli"
	"github.com/astr4liteEx/report-plugins/internal/settings"
)

const command = "spag"

//go:embed describe.json
var describeJSON []byte

var dialects = spell.Dialects

// config is x-spag.
type config struct {
	settings.Checker `json:",inline"`
	Dialect          string   `json:"dialect,omitzero"`
	Words            []string `json:"words,omitzero"`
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
	ids       []string
	dialect   string
	words     []string
	wordFiles []string
	strict    bool
}

func parseFlags(args []string) (flags, error) {
	var f flags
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
		switch {
		case a == "--strict":
			f.strict = true
		case name == "--dialect":
			v, err := value()
			if err != nil {
				return f, err
			}
			if !slices.Contains(dialects, v) {
				return f, fmt.Errorf("--dialect %s: use one of %s", v, strings.Join(dialects, ", "))
			}
			f.dialect = v
		case name == "--word":
			v, err := value()
			if err != nil {
				return f, err
			}
			f.words = append(f.words, v)
		case name == "--words":
			v, err := value()
			if err != nil {
				return f, err
			}
			f.wordFiles = append(f.wordFiles, v)
		case strings.HasPrefix(a, "-"):
			return f, fmt.Errorf("unknown flag %s", a)
		default:
			f.ids = append(f.ids, a)
		}
	}
	return f, nil
}

func run(ctx context.Context, d sdk.Description, args []string, stdout, stderr io.Writer) int {
	out := problems.New(command, stdout, stderr)
	fl, err := parseFlags(args)
	if err != nil {
		out.Notice("%v\nusage: %s", err, d.Usage)
		return problems.ExitUsage
	}

	cfg := config{Dialect: "gb"}
	loaded, err := settings.Load(ctx, command, d.Schemas.Config, &cfg)
	if err != nil {
		return out.Fail("%v", err)
	}
	for _, w := range loaded.Warnings {
		out.Notice("%s", w)
	}
	out.Strict = fl.strict || cfg.Strict
	if fl.dialect != "" {
		cfg.Dialect = fl.dialect
	}
	flagWords := slices.Clone(fl.words)
	for _, path := range fl.wordFiles {
		b, err := os.ReadFile(path)
		if err != nil {
			return out.Fail("--words: %v", err)
		}
		flagWords = append(flagWords, strings.Split(string(b), "\n")...)
	}

	harper, err := backend.Find(spell.Backend)
	if err != nil {
		return out.Fail("%v", err)
	}
	if w := harper.CheckVersion(ctx, "--version"); w != "" {
		out.Notice("%s", w)
	}

	root, err := reportcli.Root(ctx)
	if err != nil {
		return out.Fail("%v", err)
	}
	items, err := reportcli.Read(ctx, fl.ids...)
	if err != nil {
		return out.Fail("%v", err)
	}
	for _, p := range items.Skipped {
		out.Notice("skipped %s: report can't read it (report validate reports it)", p.Path)
	}
	for _, p := range items.Missing {
		out.Pass(p)
	}
	docs, err := checker.Docs(out, root, items, checker.Opts{ShowLines: true, MarkdownOnly: true, Titles: true})
	if err != nil {
		return out.Fail("%v", err)
	}
	if len(docs) == 0 {
		return out.Flush()
	}
	var ids []string
	for _, d := range docs {
		ids = append(ids, d.ID)
	}
	evidence, err := reportcli.Evidence(ctx, ids...)
	if err != nil {
		return out.Fail("%v", err)
	}
	for _, d := range docs {
		d.AddCaptions(evidence)
	}

	found, err := spell.Check(ctx, harper, docs, spell.Options{
		Dialect: cfg.Dialect, Disable: cfg.Disable, Enable: cfg.Enable,
		Words: append(slices.Clone(cfg.Words), flagWords...),
	})
	if err != nil {
		return checker.Fail(out, loaded, err)
	}
	checker.Prefix(command, found)
	return checker.Report(out, loaded, cfg.Checker, command, found, checker.Context(docs, false))
}
