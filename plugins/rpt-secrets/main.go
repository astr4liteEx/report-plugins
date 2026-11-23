// Command rpt-secrets finds secrets in a report's findings, pages and text
// evidence with betterleaks, and reports each as an error, so a gate stops
// before a report with a live credential goes out:
// `rpt secrets [<id>...] [--no-evidence] [--hash] [--strict]`.
//
// It scans finding and page files whole (frontmatter, sections and code
// blocks, where pasted output hides secrets) and the text evidence they
// link. Images aren't scanned. A secret is never printed: messages give a
// masked preview, and the allow list holds SHA-256 hashes.
package main

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/astr4liteEx/rpt/sdk"

	rptplugins "github.com/astr4liteEx/rpt-plugins"
	"github.com/astr4liteEx/rpt-plugins/internal/backend"
	"github.com/astr4liteEx/rpt-plugins/internal/leaks"
	"github.com/astr4liteEx/rpt-plugins/internal/problems"
	"github.com/astr4liteEx/rpt-plugins/internal/rptcli"
	"github.com/astr4liteEx/rpt-plugins/internal/settings"
)

const command = "secrets"

// MaxEvidence is the largest text evidence file scanned; a bigger one gets
// the warning secrets/evidenceTooLarge.
const MaxEvidence = 10 << 20

// ownRules are rpt-secrets' rules, as opposed to betterleaks'.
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
	d.Version = rptplugins.Pins().Repo
	return d
}

func main() {
	d := description()
	sdk.Main(sdk.Plugin{Description: d, Run: func(args []string, _ io.Reader, stdout, stderr io.Writer) int {
		return run(context.Background(), d, args, stdout, stderr)
	}})
}

// input is one file to scan.
type input struct {
	rel, rev string
	data     []byte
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
	checker := settings.Checker{Disable: cfg.Disable, Enable: cfg.Enable}
	var disabled []string
	for _, r := range cfg.Disable {
		r = strings.TrimPrefix(r, command+"/")
		if checker.Disabled(command, r) && !slices.Contains(ownRules, r) {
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

	var inputs []input
	var owners []string
	readFile := func(id, rev string, l *sdk.Lines) error {
		if l == nil || l.File == "" {
			return nil
		}
		b, err := os.ReadFile(l.File)
		if errors.Is(err, os.ErrNotExist) {
			return nil // gone since rpt listed it
		}
		if err != nil {
			return err
		}
		inputs = append(inputs, input{rel: rptcli.Rel(root, l.File), rev: rev, data: b})
		owners = append(owners, id)
		return nil
	}
	for _, f := range items.Findings {
		if err := readFile(f.ID, f.Rev, f.Lines); err != nil {
			return out.Fail("%v", err)
		}
	}
	for _, p := range items.Pages {
		if err := readFile(p.ID, p.Rev, p.Lines); err != nil {
			return out.Fail("%v", err)
		}
	}
	var found []sdk.Problem
	if scanEvidence && len(owners) > 0 {
		ev, err := rptcli.Evidence(ctx, owners...)
		if err != nil {
			return out.Fail("%v", err)
		}
		more, images, tooLarge := evidenceInputs(root, ev)
		inputs = append(inputs, more...)
		found = append(found, tooLarge...)
		if images > 0 {
			out.Notice("%s not scanned (rpt-secrets reads text, not images)", plural(images, "image"))
		}
	}

	var data [][]byte
	for _, in := range inputs {
		data = append(data, in.data)
	}
	ls, err := leaks.Scan(ctx, bl, data, disabled)
	if u, ok := errors.AsType[*leaks.UnknownRules](err); ok {
		return out.Fail("%v", loaded.Bad("no secret rule "+strings.Join(u.IDs, ", "), "disable"))
	}
	if err != nil {
		return out.Fail("%v", err)
	}

	if hash {
		return printHashes(stdout, inputs, ls)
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
		found = append(found, leakProblem(inputs[l.Input], l))
	}
	for _, in := range inputs {
		for _, off := range leaks.AllowMarkers(in.data) {
			line, col := leaks.LineCol(in.data, off)
			found = append(found, sdk.Problem{
				Path: in.rel, Line: line, Column: col, Rule: command + "/inlineAllow", Level: sdk.Warning,
				Message: "an allow comment has no effect in rpt-secrets; accept a value with x-secrets.allow (rpt secrets --hash prints its hash)",
				Rev:     in.rev,
			})
		}
	}
	loaded.Levels(found)
	kept, sum := checker.Filter(command, found, settings.Context{})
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

// evidenceInputs reads the text evidence the references name, once per
// file. It counts images and other binaries, which it skips, and gives a
// warning for text too large to scan.
func evidenceInputs(root string, ev []sdk.Evidence) ([]input, int, []sdk.Problem) {
	var out []input
	var tooLarge []sdk.Problem
	seen := map[string]bool{}
	images := 0
	for _, e := range ev {
		if e.File == "" || !e.Exists || seen[e.File] {
			continue
		}
		seen[e.File] = true
		st, err := os.Stat(e.File)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		rel := rptcli.Rel(root, e.File)
		head, err := readHead(e.File, 8192)
		if err != nil {
			continue
		}
		// rpt's media type (from the extension, else the content) first:
		// an image is never scanned, whatever its bytes look like.
		if strings.HasPrefix(e.MediaType, "image/") || !leaks.IsText(head) {
			images++
			continue
		}
		if st.Size() > MaxEvidence {
			tooLarge = append(tooLarge, sdk.Problem{
				Path: rel, Rule: command + "/evidenceTooLarge", Level: sdk.Warning,
				Message: fmt.Sprintf("not scanned: %d MiB, over the %d MiB limit; check it by hand", st.Size()>>20, MaxEvidence>>20),
			})
			continue
		}
		b, err := os.ReadFile(e.File)
		if err != nil {
			continue
		}
		out = append(out, input{rel: rel, data: b})
	}
	return out, images, tooLarge
}

func readHead(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	k, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:k], nil
}

// leakProblem is the error for one secret. It never holds the secret.
func leakProblem(in input, l leaks.Leak) sdk.Problem {
	msg := fmt.Sprintf("possible secret (%s): %s", l.Rule, leaks.Preview(l.Secret))
	if l.Encoded {
		msg += ", encoded"
	}
	if len(l.Others) > 0 {
		msg += "; also matched " + strings.Join(l.Others, ", ")
	}
	p := sdk.Problem{
		Path: in.rel, Line: l.Line, Column: l.Column, Rule: command + "/" + l.Rule,
		Level: sdk.Error, Message: msg, Rev: in.rev,
	}
	if l.EndLine == l.Line {
		p.EndColumn = l.EndColumn
	}
	return p
}

// printHashes writes one line per secret for the allow list: its hash,
// rule, place and preview, in file order.
func printHashes(w io.Writer, inputs []input, ls []leaks.Leak) int {
	slices.SortStableFunc(ls, func(a, b leaks.Leak) int { return strings.Compare(inputs[a.Input].rel, inputs[b.Input].rel) })
	for _, l := range ls {
		fmt.Fprintf(w, "%s  %s:%d:%d  %s  %s\n", leaks.Hash(l.Secret), inputs[l.Input].rel, l.Line, l.Column, l.Rule, leaks.Preview(l.Secret))
	}
	return problems.ExitOK
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
