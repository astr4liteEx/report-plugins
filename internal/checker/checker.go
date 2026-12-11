// Package checker is what the checker plugins share on top of the prosecheck
// tool: the report's findings and pages as prosecheck documents, setting
// errors from prosecheck named against x-<command>, and the context
// settings.Filter needs to match ignore entries.
package checker

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/astr4liteEx/report/sdk"

	"github.com/astr4liteEx/prosecheck/backend"
	"github.com/astr4liteEx/prosecheck/doc"

	"github.com/astr4liteEx/report-plugins/internal/problems"
	"github.com/astr4liteEx/report-plugins/internal/reportcli"
	"github.com/astr4liteEx/report-plugins/internal/settings"
)

// Opts say which files a plugin checks.
type Opts struct {
	// MarkdownOnly skips a finding or page whose file isn't .md, with a
	// notice: Harper and Vale would check it as plain text, frontmatter
	// and code included.
	MarkdownOnly bool
	// Titles adds each item's title as a piece (spell checks it).
	Titles bool
	// ShowLines lets the terminal view show each problem's source line.
	// Never for report-secrets: the line would show the secret.
	ShowLines bool
}

// Docs reads the findings and pages in items as documents named by their
// path relative to root, carrying their ID and rev. A file that's gone
// since report listed it is left out.
func Docs(out *problems.Out, root string, items reportcli.Items, o Opts) ([]*doc.Doc, error) {
	var docs []*doc.Doc
	add := func(id, title, rev string, l *sdk.Lines) error {
		if l == nil || l.File == "" {
			return nil
		}
		rel := reportcli.Rel(root, l.File)
		if o.MarkdownOnly && !strings.HasSuffix(l.File, ".md") {
			out.Notice("skipped %s: not a .md file", rel)
			return nil
		}
		if !o.Titles {
			title = ""
		}
		d, err := doc.FromItem(rel, id, rev, title, l)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		docs = append(docs, d)
		return nil
	}
	if o.ShowLines {
		defer func() {
			byPath := map[string]*doc.Doc{}
			for _, d := range docs {
				byPath[d.Path] = d
			}
			out.Source = func(path string, n int) (string, bool) {
				d := byPath[path]
				if d == nil || n < 1 || n > strings.Count(string(d.Text), "\n")+1 {
					return "", false
				}
				return d.Line(n), true
			}
		}()
	}
	for _, f := range items.Findings {
		if err := add(f.ID, f.Title, f.Rev, f.Lines); err != nil {
			return nil, err
		}
	}
	for _, p := range items.Pages {
		if err := add(p.ID, p.Title, p.Rev, p.Lines); err != nil {
			return nil, err
		}
	}
	return docs, nil
}

// BackendVersion reports a backend found outside the pinned copy whose version
// differs or can't be read as a <command>/backendVersion warning problem. The
// message names the actual path and version, so a gate can see what ran. It
// never stops the check; --strict fails on the warning like any other.
func BackendVersion(ctx context.Context, out *problems.Out, command string, b *backend.Backend, versionArg string) {
	if m := b.VersionMismatch(ctx, versionArg); m != nil {
		out.Add(sdk.Problem{Rule: command + "/backendVersion", Level: sdk.Warning, Message: m.ProblemMessage()})
	}
}

// Fail ends the run on err from prosecheck: a setting prosecheck can't use is
// named in x-<command> and the file that set it; anything else is the
// check failing. Both exit 3.
func Fail(out *problems.Out, l *settings.Loaded, err error) int {
	if bad, ok := errors.AsType[*doc.Bad](err); ok {
		return out.Fail("%v", l.Bad(bad.Problem, bad.Key...))
	}
	return out.Fail("%v", err)
}

// Prefix names each problem's rule after the plugin: lint/MD033.
func Prefix(command string, ps []sdk.Problem) {
	for i := range ps {
		ps[i].Rule = command + "/" + ps[i].Rule
	}
}

// Context lets settings.Filter match ignore entries against the documents:
// the ID at a path, and the text a problem points at (its span, else its
// line, or only the line when wholeLine is set).
func Context(docs []*doc.Doc, wholeLine bool) settings.Context {
	byPath := map[string]*doc.Doc{}
	for _, d := range docs {
		byPath[d.Path] = d
	}
	return settings.Context{
		ID: func(path string) string {
			if d := byPath[path]; d != nil {
				return d.ID
			}
			return ""
		},
		Span: func(p sdk.Problem) string {
			d := byPath[p.Path]
			if d == nil {
				return ""
			}
			if wholeLine {
				return d.Line(p.Line)
			}
			return d.Span(p.Line, p.Column, p.EndColumn)
		},
	}
}

// Report filters the problems by the settings, reports what's left and
// what the settings left unused, and returns the exit code.
func Report(out *problems.Out, l *settings.Loaded, c settings.Checker, command string, ps []sdk.Problem, cx settings.Context) int {
	l.Levels(ps)
	kept, sum := c.Filter(command, ps, cx)
	for _, p := range kept {
		out.Add(p)
	}
	for _, p := range l.Unused(sum) {
		out.Add(p)
	}
	if n := sum.Notice(); n != "" {
		out.Notice("%s", n)
	}
	return out.Flush()
}
