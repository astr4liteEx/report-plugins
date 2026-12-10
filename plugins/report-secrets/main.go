// Command report-secrets finds secrets in a report's findings, pages and text
// evidence with betterleaks, and reports each as an error, so a gate stops
// before a report with a live credential goes out:
// `report secrets [<id>...] [--no-evidence] [--hash] [--strict]`.
//
// It scans finding and page files whole (frontmatter, sections and code
// blocks, where pasted output hides secrets) and the text evidence they
// link. Images aren't scanned. A secret is never printed: messages give a
// masked preview, and the allow list holds SHA-256 hashes. The scanning is
// the prosecheck tool's (prosecheck secrets); this plugin reads the report through
// report and applies x-secrets.
package main

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/astr4liteEx/report/sdk"

	"github.com/astr4liteEx/prosecheck/backend"
	"github.com/astr4liteEx/prosecheck/doc"
	leaks "github.com/astr4liteEx/prosecheck/secrets"

	reportplugins "github.com/astr4liteEx/report-plugins"
	"github.com/astr4liteEx/report-plugins/internal/checker"
	"github.com/astr4liteEx/report-plugins/internal/problems"
	"github.com/astr4liteEx/report-plugins/internal/reportcli"
	"github.com/astr4liteEx/report-plugins/internal/settings"
)

const command = "secrets"

// MaxEvidence is the largest text evidence file scanned; a bigger one gets
// the warning secrets/evidenceTooLarge.
const MaxEvidence = leaks.MaxEvidence

// ownRules are report-secrets' rules, as opposed to betterleaks'.
var ownRules = []string{"inlineAllow", "evidenceTooLarge"}

//go:embed describe.json
var describeJSON []byte

// config is x-secrets. It has no ignore key: an entry's text would hold the
// secret. Accept a value by its hash in allow instead.
type config struct {
	Allow    []Allow  `json:"allow,omitzero"`
	Evidence *bool    `json:"evidence,omitzero"`
	Disable  []string `json:"disable,omitzero"`
	Enable   []string `json:"enable,omitzero"`
	Strict   bool     `json:"strict,omitzero"`
}

// Allow accepts one known value, such as a documented test key.
type Allow struct {
	SHA256 string `json:"sha256"`
	Note   string `json:"note,omitzero"`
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

func run(ctx context.Context, d sdk.Description, args []string, stdout, stderr io.Writer) int {
	out := problems.New(command, stdout, stderr)
	var ids []string
	strict, noEvidence, hash := false, false, false
	for _, a := range args {
		switch {
		case a == "--strict":
			strict = true
		case a == "--no-evidence":
			noEvidence = true
		case a == "--hash":
			hash = true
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
	scanEvidence := !noEvidence && (cfg.Evidence == nil || *cfg.Evidence)
	chk := settings.Checker{Disable: cfg.Disable, Enable: cfg.Enable}
	var disabled []string
	for _, r := range cfg.Disable {
		r = strings.TrimPrefix(r, command+"/")
		if chk.Disabled(command, r) && !slices.Contains(ownRules, r) {
			disabled = append(disabled, r)
		}
	}

	bl, err := backend.Find(leaks.Backend)
	if err != nil {
		return out.Fail("%v", err)
	}
	if w := bl.CheckVersion(ctx, "version"); w != "" {
		out.Notice("%s", w)
	}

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

	docs, err := checker.Docs(out, root, items, checker.Opts{})
	if err != nil {
		return out.Fail("%v", err)
	}
	var owners []string
	for _, d := range docs {
		owners = append(owners, d.ID)
	}
	var found []sdk.Problem
	if scanEvidence && len(owners) > 0 {
		ev, err := reportcli.Evidence(ctx, owners...)
		if err != nil {
			return out.Fail("%v", err)
		}
		got := leaks.EvidenceDocs(ev, func(abs string) string { return reportcli.Rel(root, abs) })
		docs = append(docs, got.Docs...)
		for _, l := range got.TooLarge {
			found = append(found, sdk.Problem{
				Path: l.Path, Rule: command + "/evidenceTooLarge", Level: sdk.Warning,
				Message: fmt.Sprintf("not scanned: %d MiB, over the %d MiB limit; check it by hand", l.Size>>20, MaxEvidence>>20),
			})
		}
		if got.Images > 0 {
			out.Notice("%s not scanned (report-secrets reads text, not images)", plural(got.Images, "image"))
		}
	}

	var data [][]byte
	for _, d := range docs {
		data = append(data, d.Text)
	}
	ls, err := leaks.Scan(ctx, bl, data, disabled)
	if u, ok := errors.AsType[*leaks.UnknownRules](err); ok {
		return out.Fail("%v", loaded.Bad("no secret rule "+strings.Join(u.IDs, ", "), "disable"))
	}
	if err != nil {
		return out.Fail("%v", err)
	}

	if hash {
		return printHashes(stdout, docs, ls)
	}

	allowed := map[string]bool{}
	for _, a := range cfg.Allow {
		allowed[a.SHA256] = true
	}
	nAllowed := 0
	for _, l := range ls {
		if allowed[leaks.Hash(l.Secret)] {
			nAllowed++
			continue
		}
		found = append(found, leakProblem(docs[l.Input], l))
	}
	for _, d := range docs {
		for _, off := range leaks.AllowMarkers(d.Text) {
			line, col := leaks.LineCol(d.Text, off)
			found = append(found, sdk.Problem{
				Path: d.Path, Line: line, Column: col, Rule: command + "/inlineAllow", Level: sdk.Warning,
				Message: "an allow comment has no effect in report-secrets; accept a value with x-secrets.allow (report secrets --hash prints its hash)",
				Rev:     d.Rev,
			})
		}
	}
	loaded.Levels(found)
	kept, sum := chk.Filter(command, found, settings.Context{})
	for _, p := range kept {
		out.Add(p)
	}
	var notes []string
	if nAllowed > 0 {
		notes = append(notes, plural(nAllowed, "secret")+" allowed")
	}
	if sum.Rules > 0 {
		notes = append(notes, plural(sum.Rules, "rule")+" disabled")
	}
	if len(notes) > 0 {
		out.Notice("%s by %s", strings.Join(notes, ", "), settings.ReportFile)
	}
	return out.Flush()
}

// leakProblem is the error for one secret. It never holds the secret.
func leakProblem(d *doc.Doc, l leaks.Leak) sdk.Problem {
	msg := fmt.Sprintf("possible secret (%s): %s", l.Rule, leaks.Preview(l.Secret))
	if l.Encoded {
		msg += ", encoded"
	}
	if len(l.Others) > 0 {
		msg += "; also matched " + strings.Join(l.Others, ", ")
	}
	p := sdk.Problem{
		Path: d.Path, Line: l.Line, Column: l.Column, Rule: command + "/" + l.Rule,
		Level: sdk.Error, Message: msg, Rev: d.Rev,
	}
	if l.EndLine == l.Line {
		p.EndColumn = l.EndColumn
	}
	return p
}

// printHashes writes one line per secret for the allow list: its hash,
// rule, place and preview, in file order.
func printHashes(w io.Writer, docs []*doc.Doc, ls []leaks.Leak) int {
	slices.SortStableFunc(ls, func(a, b leaks.Leak) int { return strings.Compare(docs[a.Input].Path, docs[b.Input].Path) })
	for _, l := range ls {
		fmt.Fprintf(w, "%s  %s:%d:%d  %s  %s\n", leaks.Hash(l.Secret), docs[l.Input].Path, l.Line, l.Column, l.Rule, leaks.Preview(l.Secret))
	}
	return problems.ExitOK
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
