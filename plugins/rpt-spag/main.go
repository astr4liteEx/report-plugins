// Command rpt-spag checks spelling and grammar in a report's findings and
// pages with Harper, and reports each lint as a warning:
// `rpt spag [<id>...] [--dialect gb|us|au|ca|in] [--word <w>]... [--words <file>] [--strict]`.
//
// It checks the prose a reader sees: every section and heading, the title,
// and image captions. Frontmatter values other than the title, and code,
// are skipped. Harper skips the title and captions inside a Markdown file,
// so rpt-spag hands them over as a second Markdown file per finding and maps
// each lint back to the original line.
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

const command = "spag"

//go:embed describe.json
var describeJSON []byte

var dialects = []string{"gb", "us", "au", "ca", "in"}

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
	d.Version = rptplugins.Pins().Repo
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

// file is one finding or page to check.
type file struct {
	id, abs, rel, rev string
	title             string
	titleLine         int
	lines             []string
}

// piece is a title or caption, handed to Harper in an extra file: the text,
// and where it sits in the original (col is the 1-based byte column of the
// text in that line, 0 when rpt-spag couldn't find it there).
type piece struct {
	text      string
	line, col int
}

// input is one path in the Harper call: a finding or page file, or the
// extra file of its title and captions.
type input struct {
	f      *file
	pieces []piece // nil for the file itself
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

	harper, err := backend.Find("harper-cli")
	if err != nil {
		return out.Fail("%v", err)
	}
	if w := harper.CheckVersion(ctx, "--version"); w != "" {
		out.Notice("%s", w)
	}

	root, err := rptcli.Root(ctx)
	if err != nil {
		return out.Fail("%v", err)
	}
	items, err := rptcli.Read(ctx, fl.ids...)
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
	add := func(id, title, rev string, l *sdk.Lines) {
		if l == nil || l.File == "" {
			return
		}
		f := &file{id: id, abs: l.File, rev: rev, title: title, rel: rptcli.Rel(root, l.File)}
		if pos, ok := l.Keys["title"]; ok {
			f.titleLine = pos.Line
		}
		if !strings.HasSuffix(f.abs, ".md") {
			// Harper reads only .md as Markdown; anything else would be
			// checked as plain text, code and frontmatter included.
			out.Notice("skipped %s: not a .md file", f.rel)
			return
		}
		if _, err := os.Stat(f.abs); err != nil {
			return // gone since rpt listed it; Harper would lint the path as text
		}
		files = append(files, f)
	}
	for _, f := range items.Findings {
		add(f.ID, f.Title, f.Rev, f.Lines)
	}
	for _, p := range items.Pages {
		add(p.ID, p.Title, p.Rev, p.Lines)
	}
	if len(files) == 0 {
		return out.Flush()
	}
	byID := map[string]*file{}
	var ids []string
	for _, f := range files {
		byID[f.id] = f
		ids = append(ids, f.id)
	}
	evidence, err := rptcli.Evidence(ctx, ids...)
	if err != nil {
		return out.Fail("%v", err)
	}

	// One Harper call for everything: each file, then each extra file.
	var inputs []input
	for _, f := range files {
		inputs = append(inputs, input{f: f})
	}
	for _, f := range files {
		var ps []piece
		if f.title != "" && f.titleLine > 0 {
			ps = append(ps, piece{text: f.title, line: f.titleLine, col: findIn(f.line(f.titleLine), f.title, strings.Index(f.line(f.titleLine), ":")+1)})
		}
		for _, e := range evidence {
			owner := e.Finding
			if owner == "" {
				owner = e.Page
			}
			if owner != f.id || e.Source != sdk.SourceBody || !e.Image || strings.TrimSpace(e.Text) == "" || e.Line == 0 {
				continue
			}
			col := 0
			if i := strings.Index(f.line(e.Line), "!["+e.Text+"]("); i >= 0 {
				col = i + 3
			}
			ps = append(ps, piece{text: e.Text, line: e.Line, col: col})
		}
		if len(ps) > 0 {
			inputs = append(inputs, input{f: f, pieces: ps})
		}
	}
	hargs := []string{"lint", "--format", "json", "--dialect", cfg.Dialect, "--user-dict-path", "words.txt"}
	if ign := ignoredRules(cfg); len(ign) > 0 {
		hargs = append(hargs, "--ignore", strings.Join(ign, ","))
	}
	hargs = append(hargs, "--")
	for i, in := range inputs {
		if in.pieces == nil {
			hargs = append(hargs, in.f.abs)
		} else {
			hargs = append(hargs, fmt.Sprintf("extra-%d.md", i))
		}
	}
	words := wordList(cfg.Words, flagWords)
	res, err := harper.Run(ctx, backend.Opts{
		Args: hargs,
		Stage: func(dir string) error {
			if err := os.WriteFile(filepath.Join(dir, "words.txt"), []byte(words), 0o600); err != nil {
				return err
			}
			for i, in := range inputs {
				if in.pieces == nil {
					continue
				}
				var texts []string
				for _, p := range in.pieces {
					texts = append(texts, p.text)
				}
				// One paragraph each: piece n is on line 2n+1.
				body := strings.Join(texts, "\n\n") + "\n"
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("extra-%d.md", i)), []byte(body), 0o600); err != nil {
					return err
				}
			}
			return nil
		},
	})
	if err != nil {
		return out.Fail("%v", err)
	}
	if bad := unknownRules(res.Stderr); len(bad) > 0 {
		return out.Fail("%v", loaded.Bad("Harper has no rule "+strings.Join(bad, ", "), "disable"))
	}
	if res.Code > 1 {
		return out.Fail("harper-cli failed (exit %d): %s", res.Code, firstLine(res.Stderr))
	}
	results, err := parseHarper(res.Stdout, len(inputs))
	if err != nil {
		return out.Fail("%v (%s)", err, firstLine(res.Stderr))
	}

	var found []sdk.Problem
	for i, hf := range results {
		in := inputs[i]
		for _, l := range hf.Lints {
			p := sdk.Problem{
				Path: in.f.rel, Rule: command + "/" + l.Rule, Level: sdk.Warning,
				Message: l.Message, Suggestions: suggestions(l.Suggestions), Rev: in.f.rev,
			}
			if in.pieces == nil {
				p.Line = l.Line
				if l.Line > 0 && l.Column > 0 {
					p.Column = problems.ByteColumn(in.f.line(l.Line), l.Column)
				}
			} else {
				n := (l.Line - 1) / 2
				if l.Line < 1 || (l.Line-1)%2 != 0 || n >= len(in.pieces) {
					return out.Fail("harper-cli reported line %d of the title and captions of %s, which has %d", l.Line, in.f.rel, len(in.pieces))
				}
				pc := in.pieces[n]
				p.Line = pc.line
				if pc.col > 0 && l.Column > 0 {
					p.Column = pc.col + problems.ByteColumn(pc.text, l.Column) - 1
				}
			}
			line := in.f.line(p.Line)
			if p.Column > 0 && l.MatchedText != "" && strings.HasPrefix(line[min(p.Column-1, len(line)):], l.MatchedText) {
				p.EndColumn = p.Column + len(l.MatchedText) - 1
				if l.Rule == "SpellCheck" && inHostname(line, p.Column, len(l.MatchedText)) {
					continue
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

// findIn is the 1-based byte column of text in line at or after from, or 0.
func findIn(line, text string, from int) int {
	if from < 0 || from > len(line) {
		return 0
	}
	if i := strings.Index(line[from:], text); i >= 0 {
		return from + i + 1
	}
	return 0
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
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "Note: ") {
			return l
		}
	}
	return "no output"
}
