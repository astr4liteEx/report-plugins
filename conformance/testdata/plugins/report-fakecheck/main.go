// Command report-fakecheck is the harness's reference checker: a small plugin
// built the way every stock checker is (sdk.Main, reportcli, settings,
// problems), which the harness's own tests hold to every check. It flags
// "recieve" and "very unique" as warnings.
package main

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/astr4liteEx/report/sdk"

	reportplugins "github.com/astr4liteEx/report-plugins"
	"github.com/astr4liteEx/report-plugins/internal/problems"
	"github.com/astr4liteEx/report-plugins/internal/reportcli"
	"github.com/astr4liteEx/report-plugins/internal/settings"
)

const command = "fakecheck"

//go:embed describe.json
var describeJSON []byte

type config struct {
	settings.Checker `json:",inline"`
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
		return run(d, args, stdout, stderr)
	}})
}

var words = []struct{ text, rule, fix string }{
	{"recieve", command + "/typo", "receive"},
	{"very unique", command + "/unique", "unique"},
}

func run(d sdk.Description, args []string, stdout, stderr io.Writer) int {
	out := problems.New(command, stdout, stderr)
	var ids []string
	strict := false
	for _, a := range args {
		switch {
		case a == "--strict":
			strict = true
		case strings.HasPrefix(a, "-"):
			out.Notice("unknown flag %s\nusage: %s", a, d.Usage)
			return problems.ExitUsage
		default:
			ids = append(ids, a)
		}
	}
	ctx := context.Background()
	cfg := config{}
	loaded, err := settings.Load(ctx, command, d.Schemas.Config, &cfg)
	if err != nil {
		return out.Fail("%v", err)
	}
	for _, w := range loaded.Warnings {
		out.Notice("%s", w)
	}
	out.Strict = strict || cfg.Strict

	root, err := reportcli.Root(ctx)
	if err != nil {
		return out.Fail("%v", err)
	}
	items, err := reportcli.Read(ctx, ids...)
	if err != nil {
		return out.Fail("%v", err)
	}
	for _, p := range items.Skipped {
		out.Notice("skipped %s: report can't read it (report validate reports it)", p.Path)
	}
	for _, p := range items.Missing {
		out.Pass(p)
	}

	type file struct{ id, abs, rev string }
	var files []file
	for _, f := range items.Findings {
		files = append(files, file{f.ID, f.Lines.File, f.Rev})
	}
	for _, p := range items.Pages {
		files = append(files, file{p.ID, p.Lines.File, p.Rev})
	}
	idOf, lineOf := map[string]string{}, map[string][]string{}
	var found []sdk.Problem
	for _, f := range files {
		b, err := os.ReadFile(f.abs)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue // gone since report listed it
			}
			return out.Fail("%v", err)
		}
		path := reportcli.Rel(root, f.abs)
		idOf[path] = f.id
		lines := strings.Split(string(b), "\n")
		lineOf[path] = lines
		for n, line := range lines {
			for _, w := range words {
				at := 0
				for {
					i := strings.Index(line[at:], w.text)
					if i < 0 {
						break
					}
					col := at + i + 1
					found = append(found, sdk.Problem{
						Path: path, Line: n + 1, Column: col, EndColumn: col + len(w.text) - 1,
						Rule: w.rule, Level: sdk.Warning, Message: `"` + w.text + `" reads better as "` + w.fix + `"`,
						Suggestions: []string{w.fix}, Rev: f.rev,
					})
					at += i + len(w.text)
				}
			}
		}
	}
	loaded.Levels(found)
	kept, sum := cfg.Filter(command, found, settings.Context{
		ID: func(path string) string { return idOf[path] },
		Span: func(p sdk.Problem) string {
			if ls := lineOf[p.Path]; p.Line > 0 && p.Line <= len(ls) {
				return ls[p.Line-1]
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
