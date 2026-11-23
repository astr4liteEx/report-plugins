// Command rpt-style checks wording and house style in a report's findings
// and pages with Vale, and reports each alert: `rpt style [<id>...] [--all]
// [--strict]`. The shipped rpt style is on by default; a team adds its own
// Vale styles under ~/.config/rpt/plugins/style/styles/ and picks them with
// x-style.styles. It checks body prose, headings, the title and captions,
// never code or other frontmatter keys, and has no spelling rules (rpt-spag
// owns spelling).
package main

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/astr4liteEx/rpt/sdk"

	rptplugins "github.com/astr4liteEx/rpt-plugins"
	"github.com/astr4liteEx/rpt-plugins/internal/backend"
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

// file is one finding or page to check.
type file struct {
	id, abs, rel, rev string
	lines             []string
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
	minLevel := "warning"
	if all || cfg.Suggestions {
		minLevel = "suggestion"
	}
	notice, err := checkStyles(loaded, cfg.Styles)
	if err != nil {
		return out.Fail("%v", err)
	}
	if notice != "" {
		out.Notice("%s", notice)
	}

	vale, err := backend.Find("vale")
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
	var files []*file
	byAbs := map[string]*file{}
	add := func(id, rev string, l *sdk.Lines) {
		if l == nil || l.File == "" {
			return
		}
		f := &file{id: id, abs: l.File, rev: rev, rel: rptcli.Rel(root, l.File)}
		if !strings.HasSuffix(f.abs, ".md") {
			out.Notice("skipped %s: not a .md file", f.rel)
			return
		}
		if _, err := os.Stat(f.abs); err != nil {
			// Gone since rpt listed it. Vale fails the whole call on a
			// missing path among several.
			return
		}
		files = append(files, f)
		byAbs[f.abs] = f
	}
	for _, f := range items.Findings {
		add(f.ID, f.Rev, f.Lines)
	}
	for _, p := range items.Pages {
		add(p.ID, p.Rev, p.Lines)
	}

	// Stage the styles before deciding anything about rules, since the
	// rule names come from the staged folders.
	var rules map[string][]string
	stage := func(dir string) error {
		var err error
		rules, err = stageStyles(dir, cfg.Styles)
		if err != nil {
			return err
		}
		if key, bad := unknownRules(cfg, rules); bad != nil {
			return &badRule{key, bad}
		}
		return os.WriteFile(filepath.Join(dir, ".vale.ini"), []byte(valeINI(cfg.Styles, minLevel, cfg)), 0o600)
	}
	if len(files) == 0 {
		// Still check the settings, so a typo in a rule name shows.
		dir, err := os.MkdirTemp("", "rpt-style-")
		if err != nil {
			return out.Fail("%v", err)
		}
		defer os.RemoveAll(dir)
		if err := stage(dir); err != nil {
			return failStage(out, loaded, err)
		}
		return out.Flush()
	}
	vargs := []string{"--no-global", "--config", ".vale.ini", "--output=JSON", "--no-exit", "--"}
	for _, f := range files {
		vargs = append(vargs, f.abs)
	}
	res, err := vale.Run(ctx, backend.Opts{Args: vargs, Stage: stage})
	if err != nil {
		return failStage(out, loaded, err)
	}
	if res.Code != 0 {
		return out.Fail("vale failed (exit %d): %s", res.Code, valeFailure(res.Stderr))
	}
	alerts, err := parseVale(res.Stdout)
	if err != nil {
		return out.Fail("%v", err)
	}

	var found []sdk.Problem
	for path, as := range alerts {
		f := byAbs[filepath.Clean(path)]
		if f == nil {
			return out.Fail("vale reported %s, which rpt-style didn't ask about", path)
		}
		for _, a := range as {
			p := sdk.Problem{
				Path: f.rel, Line: a.Line, Rule: command + "/" + a.Check,
				Level: sdk.Warning, Message: a.Message, Suggestions: a.Suggestions, Rev: f.rev,
			}
			if len(a.Suggestions) == 0 {
				p.Suggestions = nil
			}
			if a.Severity == "error" {
				p.Level = sdk.Error
			}
			if line := f.line(a.Line); len(a.Span) == 2 && a.Span[0] > 0 && line != "" {
				p.Column = problems.ByteColumn(line, a.Span[0])
				// A match across a line break ends past this line.
				p.EndColumn = min(problems.ByteColumn(line, a.Span[1]+1)-1, len(line))
				if p.EndColumn < p.Column {
					p.EndColumn = 0
				}
			}
			found = append(found, p)
		}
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
			f := rels[p.Path]
			if f == nil {
				return ""
			}
			line := f.line(p.Line)
			if p.Column > 0 && p.EndColumn >= p.Column && p.EndColumn <= len(line) {
				return line[p.Column-1 : p.EndColumn]
			}
			return line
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

// badRule is a disable or enable entry that names no rule of the styles in
// use.
type badRule struct {
	key   string
	rules []string
}

func (e *badRule) Error() string { return "no rule " + strings.Join(e.rules, ", ") }

// failStage turns a staging error into exit 3, naming the setting when one
// is to blame.
func failStage(out *problems.Out, l *settings.Loaded, err error) int {
	if br, ok := errors.AsType[*badRule](err); ok {
		return out.Fail("%v", l.Bad("not a rule of the styles in use: "+strings.Join(br.rules, ", "), br.key))
	}
	return out.Fail("%v", err)
}

// line is the file's nth line (1-based) without its line ending, or "".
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

func firstLine(b []byte) string {
	for l := range strings.Lines(string(b)) {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return "no output"
}
