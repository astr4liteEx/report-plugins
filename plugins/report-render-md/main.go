// Command report-render-md renders an assembled report as a portable Markdown
// folder: `report assemble | report render-md --out <dir>` writes
// <dir>/report.md and the evidence it shows in <dir>/evidence/.
//
// It is a renderer: it reads the report record, writes only --out, never
// changes the report, and prints nothing on stdout. On an error problem in
// its input (report assemble found the report broken) it writes nothing,
// passes the problem on and exits 1. The layout is fixed and lint clean:
// a summary, then the pages and findings in the report's order. It works
// the same after report redact.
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

	"github.com/astr4liteEx/report/sdk"

	reportplugins "github.com/astr4liteEx/report-plugins"
	"github.com/astr4liteEx/report-plugins/internal/problems"
	"github.com/astr4liteEx/report-plugins/internal/settings"
)

const command = "render-md"

//go:embed describe.json
var describeJSON []byte

// config is x-render-md.
type config struct {
	Author string `json:"author,omitzero"`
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
	sdk.Main(sdk.Plugin{Description: d, Run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
		return run(context.Background(), d, args, stdin, stdout, stderr)
	}})
}

// flags are the command line.
type flags struct {
	out, title, client, period, author string
	force                              bool
}

func parse(args []string) (flags, error) {
	var f flags
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(a, "=")
		dest := map[string]*string{"--out": &f.out, "--title": &f.title, "--client": &f.client, "--period": &f.period, "--author": &f.author}[name]
		switch {
		case dest != nil:
			if !hasVal {
				if i+1 >= len(args) {
					return f, fmt.Errorf("%s needs a value", name)
				}
				i++
				val = args[i]
			}
			*dest = val
		case a == "--force":
			f.force = true
		default:
			return f, fmt.Errorf("unknown argument %s", a)
		}
	}
	if f.out == "" {
		return f, errors.New("--out is required: the folder to write report.md and evidence/ in")
	}
	return f, nil
}

func run(ctx context.Context, d sdk.Description, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	out := problems.New(command, stdout, stderr)
	f, err := parse(args)
	if err != nil {
		out.Notice("%v\nusage: %s", err, d.Usage)
		return problems.ExitUsage
	}
	var cfg config
	loaded, err := settings.Load(ctx, command, d.Schemas.Config, &cfg)
	if err != nil {
		return out.Fail("%v", err)
	}
	for _, w := range loaded.Warnings {
		out.Notice("%s", w)
	}
	if f.author == "" {
		f.author = cfg.Author
	}
	if f.out, err = filepath.Abs(f.out); err != nil {
		return out.Fail("--out: %v", err)
	}

	var reports []sdk.Report
	refuse := false // an upstream error or a malformed line: render nothing
	for rec, err := range sdk.Records(stdin) {
		if le, ok := errors.AsType[*sdk.LineError](err); ok {
			// Report every malformed line, not only the first, and keep reading.
			out.Add(sdk.Problem{Path: "-", Line: le.Line, Rule: "input", Level: sdk.Error, Message: fmt.Sprintf("not a record: %v", le.Err)})
			refuse = true
			continue
		}
		if err != nil {
			return out.Fail("reading stdin: %v", err)
		}
		if rec.Kind == sdk.KindProblem {
			// A renderer passes upstream problems on, then acts on none of it.
			if _, err := stdout.Write(append(rec.Raw, '\n')); err != nil {
				return out.Fail("writing a problem: %v", err)
			}
			var p struct {
				Level sdk.Level `json:"level"`
			}
			refuse = refuse || json.Unmarshal(rec.Raw, &p) == nil && p.Level == sdk.Error
			continue
		}
		if rec.Kind != sdk.KindReport {
			continue // assemble's warnings, and anything else, aren't rendered
		}
		var r sdk.Report
		if err := json.Unmarshal(rec.Raw, &r); err != nil {
			return out.Fail("a report record report-render-md can't read: %v", err)
		}
		reports = append(reports, r)
	}
	if refuse {
		if code := out.Flush(); code != problems.ExitOK {
			return code
		}
		return problems.ExitProblems
	}
	if len(reports) != 1 {
		out.Notice("want one report record on stdin (report assemble | report render-md), got %d", len(reports))
		return problems.ExitUsage
	}
	r := reports[0]

	if code := checkOut(out, f, r); code >= 0 {
		return code
	}
	doc, files, missing := render(r, f)
	for _, m := range missing {
		out.Notice("skipped %s: the file is missing", m)
	}
	if err := write(f, doc, files); err != nil {
		return out.Fail("%v", err)
	}
	out.Notice("wrote %s: %s, %s, %s", filepath.Join(f.out, "report.md"),
		plural(len(r.Findings), "finding"), plural(len(r.Pages), "page"), plural(len(files), "evidence file"))
	return problems.ExitOK
}

// checkOut refuses an --out inside the report, or one already holding
// files unless --force. A non-negative code means stop with it.
func checkOut(out *problems.Out, f flags, r sdk.Report) int {
	roots := map[string]bool{}
	if dir := os.Getenv("REPORT_REPORT_DIR"); dir != "" {
		roots[filepath.Clean(dir)] = true
	}
	for _, a := range allAssets(r) {
		if a.Path != "" && strings.HasSuffix(a.File, filepath.FromSlash(a.Path)) {
			roots[filepath.Clean(strings.TrimSuffix(a.File, filepath.FromSlash(a.Path)))] = true
		}
	}
	for root := range roots {
		if f.out == root || strings.HasPrefix(f.out, root+string(filepath.Separator)) {
			out.Notice("--out %s is inside the report: a renderer never writes there", f.out)
			return problems.ExitUsage
		}
	}
	entries, err := os.ReadDir(f.out)
	if err == nil && len(entries) > 0 && !f.force {
		out.Notice("--out %s isn't empty; --force replaces its report.md and evidence/", f.out)
		return problems.ExitUsage
	}
	return -1
}

// write writes report.md and the evidence; with --force it first removes
// the report.md and evidence/ a previous run left.
func write(f flags, doc string, files []evidence) error {
	if f.force {
		os.Remove(filepath.Join(f.out, "report.md"))
		os.RemoveAll(filepath.Join(f.out, "evidence"))
	}
	if len(files) > 0 {
		if err := os.MkdirAll(filepath.Join(f.out, "evidence"), 0o755); err != nil {
			return err
		}
	}
	for _, e := range files {
		data, err := os.ReadFile(e.from)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(f.out, filepath.FromSlash(e.to)), data, 0o644); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(f.out, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(f.out, "report.md"), []byte(doc), 0o644)
}

// evidence is one file copied: from its absolute path to evidence/<name>.
type evidence struct {
	from, to string
	image    bool
	caption  string
}

func allAssets(r sdk.Report) []sdk.Asset {
	var as []sdk.Asset
	for _, f := range r.Findings {
		as = append(as, f.Assets...)
	}
	for _, p := range r.Pages {
		as = append(as, p.Assets...)
	}
	return as
}

// render lays the report out. It returns the Markdown, the files to copy,
// and the assets whose files are missing.
func render(r sdk.Report, f flags) (string, []evidence, []string) {
	var b strings.Builder
	title := f.title
	if title == "" {
		title = "Penetration test report"
	}
	fmt.Fprintf(&b, "# %s\n", inline(title))
	var facts []string
	for _, kv := range [][2]string{{"Client", f.client}, {"Period", f.period}, {"Author", f.author}} {
		if kv[1] != "" {
			facts = append(facts, fmt.Sprintf("**%s:** %s", kv[0], inline(kv[1])))
		}
	}
	if len(facts) > 0 {
		b.WriteString("\n" + strings.Join(facts, "  \n") + "\n")
	}

	files := &copier{byFile: map[string]*evidence{}, used: map[string]bool{}}
	var missing []string

	b.WriteString("\n## Summary\n\n| Severity | Findings |\n| --- | ---: |\n")
	for _, s := range r.Severities {
		fmt.Fprintf(&b, "| %s | %d |\n", cell(string(s)), r.Summary[s])
	}
	findings := slices.Clone(r.Findings)
	rank := map[sdk.Severity]int{}
	for i, s := range r.Severities {
		rank[s] = i
	}
	slices.SortStableFunc(findings, func(a, c sdk.Finding) int {
		if d := rank[a.Severity] - rank[c.Severity]; d != 0 {
			return d
		}
		return strings.Compare(a.ID, c.ID)
	})
	if len(findings) > 0 {
		b.WriteString("\n| ID | Title | Severity | Targets |\n| --- | --- | --- | --- |\n")
		for _, fd := range findings {
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", cell(fd.ID), cell(fd.Title), cell(string(fd.Severity)), cell(targets(fd.Targets)))
		}
	}

	pages := map[string]sdk.Page{}
	for _, p := range r.Pages {
		pages[p.ID] = p
	}
	order := r.Order
	if !slices.Contains(order, "findings") {
		order = append(slices.Clone(order), "findings")
	}
	for _, part := range order {
		if part == "findings" {
			for _, fd := range findings {
				fmt.Fprintf(&b, "\n## %s %s\n\n**Severity:** %s", inline(fd.ID), inline(fd.Title), inline(string(fd.Severity)))
				if t := targets(fd.Targets); t != "" {
					fmt.Fprintf(&b, "  \n**Targets:** %s", inline(t))
				}
				b.WriteString("\n")
				var shown []string
				for _, s := range sections(r.Sections, fd.Sections) {
					text := files.relink(fd.Assets, fd.Sections[s.Key], &missing)
					if strings.TrimSpace(text) == "" {
						continue
					}
					shown = append(shown, text)
					fmt.Fprintf(&b, "\n### %s\n\n%s\n", inline(s.Heading), body(text, 2))
				}
				b.WriteString(files.listed(fd.Assets, shown, &missing))
			}
			continue
		}
		p, ok := pages[part]
		if !ok {
			continue
		}
		text := files.relink(p.Assets, p.Body, &missing)
		fmt.Fprintf(&b, "\n## %s\n", inline(p.Title))
		if strings.TrimSpace(text) != "" {
			fmt.Fprintf(&b, "\n%s\n", body(text, 1))
		}
		b.WriteString(files.listed(p.Assets, []string{text}, &missing))
	}
	slices.Sort(missing)
	return b.String(), files.list, slices.Compact(missing)
}

// sections are a finding's sections in the report's heading order, then
// any others it has, by key, headed by the key.
func sections(order []sdk.Section, have map[string]string) []sdk.Section {
	var out []sdk.Section
	for _, s := range order {
		if _, ok := have[s.Key]; ok {
			out = append(out, s)
		}
	}
	var extra []string
	for k := range have {
		if !slices.ContainsFunc(order, func(s sdk.Section) bool { return s.Key == k }) {
			extra = append(extra, k)
		}
	}
	slices.Sort(extra)
	for _, k := range extra {
		out = append(out, sdk.Section{Key: k, Heading: k})
	}
	return out
}

// targets is a finding's targets as host:port/protocol, comma-separated.
func targets(ts []sdk.Target) string {
	var out []string
	for _, t := range ts {
		host, port, proto := t.Host, t.Port, t.Protocol
		if t.Row != nil {
			if host == "" {
				host = t.Row.Host
			}
			if port == 0 {
				port = t.Row.Port
			}
			if proto == "" {
				proto = t.Row.Protocol
			}
		}
		if host == "" {
			host = t.Scope
		}
		s := host
		if port > 0 {
			s += fmt.Sprintf(":%d", port)
		}
		if proto != "" {
			s += "/" + proto
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

// copier names and collects the evidence files.
type copier struct {
	byFile map[string]*evidence
	used   map[string]bool
	list   []evidence
}

// name is the file's evidence/ path, given on first use: its base name,
// or with a number added when another file has that name.
func (c *copier) name(a sdk.Asset) *evidence {
	if e, ok := c.byFile[a.File]; ok {
		return e
	}
	base := filepath.Base(a.File)
	name := base
	ext := filepath.Ext(base)
	for n := 2; c.used[name]; n++ {
		name = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(base, ext), n, ext)
	}
	c.used[name] = true
	e := &evidence{from: a.File, to: "evidence/" + name, image: a.Image || strings.HasPrefix(a.MediaType, "image/"), caption: a.Text}
	c.byFile[a.File] = e
	c.list = append(c.list, *e)
	return e
}

// relink points the links in text at the evidence/ copies of the assets'
// files. A missing file is noted, and its link left as it was.
func (c *copier) relink(as []sdk.Asset, text string, missing *[]string) string {
	for _, a := range as {
		if a.File == "" || !strings.Contains(text, a.File) {
			continue
		}
		if !exists(a.File) {
			*missing = append(*missing, display(a))
			continue
		}
		text = strings.ReplaceAll(text, a.File, c.name(a).to)
	}
	return text
}

// listed is the Evidence section for the assets no shown text links: an
// image is shown, any other file linked.
func (c *copier) listed(as []sdk.Asset, shown []string, missing *[]string) string {
	var lines []string
	seen := map[string]bool{}
	for _, a := range as {
		if a.File == "" || seen[a.File] {
			continue
		}
		seen[a.File] = true
		if !exists(a.File) {
			*missing = append(*missing, display(a))
			continue
		}
		e := c.name(a)
		if slices.ContainsFunc(shown, func(t string) bool { return strings.Contains(t, "("+e.to) }) {
			continue
		}
		label := e.caption
		if label == "" {
			label = filepath.Base(e.to)
		}
		if e.image {
			lines = append(lines, fmt.Sprintf("![%s](%s)", inline(label), e.to))
		} else {
			lines = append(lines, fmt.Sprintf("- [%s](%s)", inline(label), e.to))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	// Images go one per paragraph; links make one list.
	var b strings.Builder
	b.WriteString("\n### Evidence\n")
	inList := false
	for _, l := range lines {
		isItem := strings.HasPrefix(l, "- ")
		if !isItem || !inList {
			b.WriteString("\n")
		}
		b.WriteString(l + "\n")
		inList = isItem
	}
	return b.String()
}

func display(a sdk.Asset) string {
	if a.Path != "" {
		return a.Path
	}
	return a.File
}

func exists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

// body is Markdown text set under a heading: its own headings pushed down
// by levels, outside code fences, and trailing spaces tidied (two or more
// stay a line break, as two).
func body(text string, levels int) string {
	var out []string
	fence := ""
	for _, l := range strings.Split(strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), "\n") {
		trimmed := strings.TrimLeft(l, " ")
		switch {
		case fence == "" && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")):
			fence = trimmed[:3]
		case fence != "" && strings.HasPrefix(trimmed, fence):
			fence = ""
		case fence != "":
		case strings.HasPrefix(l, "#"):
			if n := len(l) - len(strings.TrimLeft(l, "#")); n <= 6 && (len(l) == n || l[n] == ' ') {
				l = strings.Repeat("#", min(n+levels, 6)) + l[n:]
			}
		}
		if fence == "" || strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			kept := strings.TrimRight(l, " \t")
			if len(l)-len(kept) >= 2 && strings.HasSuffix(l, "  ") && kept != "" {
				kept += "  "
			}
			l = kept
		}
		out = append(out, l)
	}
	return strings.TrimLeft(strings.Join(out, "\n"), "\n")
}

// inline is text for one line: line breaks become spaces.
func inline(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// cell is text for a table cell: one line, pipes escaped.
func cell(s string) string {
	return strings.ReplaceAll(inline(s), "|", `\|`)
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
