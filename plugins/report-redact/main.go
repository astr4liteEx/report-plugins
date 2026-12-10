// Command report-redact masks secrets, and on request client terms and hosts,
// in an assembled report, so it can be shared:
// `report assemble | report redact [--out <dir>] [--terms <file>] [--hosts] | <renderer>`.
//
// It is a filter. It rewrites each report record's text (every string,
// sections and x- keys included) and the text evidence it links. Changed
// evidence is copied, masked, into --out and the record points at the
// copies; the report's own files are never touched. Other records pass
// through unchanged. Secrets are found by the prosecheck tool's betterleaks
// rules (those report-secrets uses) and masked as [REDACTED:<rule>], allowed
// ones too. Images aren't read: they pass through, or with --drop-images
// are left out.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/astr4liteEx/report/sdk"

	"github.com/astr4liteEx/prosecheck/backend"
	"github.com/astr4liteEx/prosecheck/redact"
	"github.com/astr4liteEx/prosecheck/secrets"

	reportplugins "github.com/astr4liteEx/report-plugins"
	"github.com/astr4liteEx/report-plugins/internal/problems"
	"github.com/astr4liteEx/report-plugins/internal/settings"
)

const command = "redact"

//go:embed describe.json
var describeJSON []byte

// config is x-redact.
type config struct {
	Terms      []term `json:"terms,omitzero"`
	Hosts      bool   `json:"hosts,omitzero"`
	DropImages bool   `json:"drop_images,omitzero"`
}

// term is a terms entry: a string (replaced by [CLIENT]) or {term, label}.
type term redact.Term

func (t *term) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		t.Term = s
		return nil
	}
	var v struct {
		Term  string `json:"term"`
		Label string `json:"label,omitzero"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	t.Term, t.Label = v.Term, v.Label
	return nil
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
	out, terms                string
	hosts, dropImages, dryRun bool
}

func parse(args []string) (flags, error) {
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
		var err error
		switch name {
		case "--out":
			f.out, err = value()
		case "--terms":
			f.terms, err = value()
		case "--hosts":
			f.hosts = true
		case "--drop-images":
			f.dropImages = true
		case "--dry-run":
			f.dryRun = true
		default:
			return f, fmt.Errorf("unknown argument %s", a)
		}
		if err != nil {
			return f, err
		}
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
	o := redact.Options{}
	for _, t := range cfg.Terms {
		o.Terms = append(o.Terms, redact.Term(t))
	}
	if f.terms != "" {
		data, err := os.ReadFile(f.terms)
		if err != nil {
			return out.Fail("--terms: %v", err)
		}
		for l := range strings.Lines(string(data)) {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
				o.Terms = append(o.Terms, redact.Term{Term: l})
			}
		}
	}
	r := &redactor{
		ctx: ctx, out: out, stdout: stdout, opts: o, outDir: f.out,
		hosts: f.hosts || cfg.Hosts, dropImages: f.dropImages || cfg.DropImages, dryRun: f.dryRun,
	}
	if r.outDir != "" {
		if r.outDir, err = filepath.Abs(r.outDir); err != nil {
			return out.Fail("--out: %v", err)
		}
	}

	r.bl, err = backend.Find(secrets.Backend)
	if err != nil {
		return out.Fail("%v", err)
	}
	if w := r.bl.CheckVersion(ctx, "version"); w != "" {
		out.Notice("%s", w)
	}

	for rec, err := range sdk.Records(stdin) {
		if le, ok := errors.AsType[*sdk.LineError](err); ok {
			// The protocol's form for a line that isn't a record: an
			// error problem at it, which also makes the exit 1.
			out.Add(sdk.Problem{Path: "-", Line: le.Line, Rule: "input", Level: sdk.Error, Message: fmt.Sprintf("not a record: %v", le.Err)})
			continue
		}
		if err != nil {
			return out.Fail("reading stdin: %v", err)
		}
		if rec.Kind != sdk.KindReport {
			// Problems and other records pass through: a renderer
			// downstream stops on an error problem.
			if !r.dryRun {
				stdout.Write(append(rec.Raw, '\n'))
			}
			continue
		}
		if code := r.report(rec.Raw); code >= 0 {
			return code
		}
	}
	return out.Flush()
}

// redactor redacts the report records of one run.
type redactor struct {
	ctx                       context.Context
	out                       *problems.Out
	stdout                    io.Writer
	bl                        *backend.Backend
	opts                      redact.Options
	outDir                    string
	hosts, dropImages, dryRun bool
}

// slot is one string in the record: where it is, to report a change, and
// how to set it.
type slot struct {
	owner string // the finding or page path it belongs to, else ""
	field string // its place in the owner (sections.poc) or the record
	get   func() string
	set   func(string)
}

// skipped are members whose strings are names, not prose: report's kinds and
// media types, and the file paths a renderer opens.
var skipped = []string{"kind", "file", "media_type", "source", "ref"}

// collect gathers every string in v, by place.
func collect(v any, owner, field string, out *[]slot) {
	join := func(k string) string {
		if field == "" {
			return k
		}
		return field + "." + k
	}
	switch x := v.(type) {
	case map[string]any:
		if p, ok := x["path"].(string); ok && (x["kind"] == "finding" || x["kind"] == "page") {
			owner, field = p, ""
		}
		for _, k := range slices.Sorted(func(yield func(string) bool) {
			for k := range x {
				if !yield(k) {
					return
				}
			}
		}) {
			if slices.Contains(skipped, k) || (k == "path" && strings.Contains(field, "assets[")) {
				continue
			}
			if _, ok := x[k].(string); ok {
				*out = append(*out, slot{owner, join(k), func() string { return x[k].(string) }, func(v string) { x[k] = v }})
				continue
			}
			collect(x[k], owner, join(k), out)
		}
	case []any:
		for i := range x {
			if _, ok := x[i].(string); ok {
				*out = append(*out, slot{owner, fmt.Sprintf("%s[%d]", field, i), func() string { return x[i].(string) }, func(v string) { x[i] = v }})
				continue
			}
			collect(x[i], owner, fmt.Sprintf("%s[%d]", field, i), out)
		}
	}
}

// assets are every assets entry in the record: the findings' and pages'.
func assets(m map[string]any) []map[string]any {
	var out []map[string]any
	for _, list := range []string{"findings", "pages"} {
		items, _ := m[list].([]any)
		for _, it := range items {
			o, _ := it.(map[string]any)
			as, _ := o["assets"].([]any)
			for _, a := range as {
				if am, ok := a.(map[string]any); ok {
					out = append(out, am)
				}
			}
		}
	}
	return out
}

// hostsOf are the scope and target hosts, scope rows first.
func hostsOf(m map[string]any) []string {
	var hs []string
	add := func(v any) {
		if s, ok := v.(string); ok && s != "" && !slices.Contains(hs, s) {
			hs = append(hs, s)
		}
	}
	rows, _ := m["scope"].([]any)
	for _, r := range rows {
		if o, ok := r.(map[string]any); ok {
			add(o["host"])
		}
	}
	findings, _ := m["findings"].([]any)
	for _, f := range findings {
		o, _ := f.(map[string]any)
		ts, _ := o["targets"].([]any)
		for _, t := range ts {
			to, _ := t.(map[string]any)
			add(to["host"])
			if row, ok := to["row"].(map[string]any); ok {
				add(row["host"])
			}
		}
	}
	return hs
}

// report redacts one report record and writes it. A non-negative code
// means stop with it.
func (r *redactor) report(raw []byte) int {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		r.out.Notice("a report record report-redact can't read: %v", err)
		return problems.ExitFailed
	}
	as := assets(m)
	opts := r.opts
	if r.hosts {
		opts.Hosts = hostsOf(m)
	}

	// Text evidence, once per file, named by its report path.
	var ev []sdk.Evidence
	roots := map[string]bool{}
	for _, a := range as {
		e := sdk.Evidence{Kind: sdk.KindEvidence, Exists: true}
		e.File, _ = a["file"].(string)
		e.Path, _ = a["path"].(string)
		e.MediaType, _ = a["media_type"].(string)
		if e.File == "" {
			continue
		}
		opts.Keep = append(opts.Keep, e.File)
		if e.Path != "" && strings.HasSuffix(e.File, filepath.FromSlash(e.Path)) {
			roots[strings.TrimSuffix(e.File, filepath.FromSlash(e.Path))] = true
		}
		ev = append(ev, e)
	}
	if dir := os.Getenv("REPORT_REPORT_DIR"); dir != "" {
		roots[filepath.Clean(dir)+string(filepath.Separator)] = true
	}
	for root := range roots {
		if r.outDir != "" && (r.outDir+string(filepath.Separator) == root || strings.HasPrefix(r.outDir+string(filepath.Separator), root)) {
			r.out.Notice("--out %s is inside the report: masked copies never go there", r.outDir)
			return problems.ExitUsage
		}
	}
	fileOf := map[string]string{}
	for _, e := range ev {
		if e.Path != "" {
			fileOf[e.Path] = e.File
		}
	}
	got := secrets.EvidenceDocs(ev, func(abs string) string {
		for p, f := range fileOf {
			if f == abs {
				return p
			}
		}
		return abs
	})
	if len(got.TooLarge) > 0 {
		// Passing it on unmasked could leak what this run is for.
		return r.out.Fail("%s is %d MiB, over the %d MiB report-redact reads; mask it by hand or remove it from the report", got.TooLarge[0].Path, got.TooLarge[0].Size>>20, secrets.MaxEvidence>>20)
	}

	var slots []slot
	collect(m, "", "", &slots)
	texts := make([][]byte, 0, len(slots)+len(got.Docs))
	for _, s := range slots {
		texts = append(texts, []byte(s.get()))
	}
	for _, d := range got.Docs {
		texts = append(texts, d.Text)
	}
	masked, changes, err := redact.Redact(r.ctx, r.bl, texts, opts)
	if err != nil {
		return r.out.Fail("%v", err)
	}

	if r.dryRun {
		for _, c := range changes {
			p := sdk.Problem{Level: sdk.Warning, Rule: command + "/" + rule(c)}
			if c.Input < len(slots) {
				s := slots[c.Input]
				p.Path = s.owner
				where := s.field
				if s.owner == "" {
					where = "the report's " + s.field
				}
				p.Message = fmt.Sprintf("%s: would replace %s with %s", where, c.Was, c.With)
			} else {
				p.Path, p.Line, p.Column, p.EndColumn = got.Docs[c.Input-len(slots)].Path, c.Line, c.Column, c.EndColumn
				p.Message = fmt.Sprintf("would replace %s with %s", c.Was, c.With)
			}
			r.out.Add(p)
		}
		r.out.Notice("%s", r.summary(changes, len(slots), got.Images, ""))
		return -1
	}

	for i, s := range slots {
		if !bytes.Equal(masked[i], texts[i]) {
			s.set(string(masked[i]))
		}
	}
	// Changed evidence goes to the output folder, at its report path.
	moved := map[string]string{}
	for j, d := range got.Docs {
		i := len(slots) + j
		if bytes.Equal(masked[i], texts[i]) {
			continue
		}
		if r.outDir == "" {
			if r.outDir, err = os.MkdirTemp("", "report-redact-"); err != nil {
				return r.out.Fail("%v", err)
			}
		}
		dest := filepath.Join(r.outDir, filepath.FromSlash(d.Path))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return r.out.Fail("%v", err)
		}
		if err := os.WriteFile(dest, masked[i], 0o644); err != nil {
			return r.out.Fail("%v", err)
		}
		moved[fileOf[d.Path]] = dest
	}
	r.relink(m, slots, as, moved)
	if r.dropImages {
		r.drop(m, slots)
	}

	b, err := json.Marshal(m, json.Deterministic(true))
	if err != nil {
		return r.out.Fail("%v", err)
	}
	if _, err := r.stdout.Write(append(b, '\n')); err != nil {
		return r.out.Fail("writing output: %v", err)
	}
	where := ""
	if len(moved) > 0 {
		where = r.outDir
	}
	r.out.Notice("%s", r.summary(changes, len(slots), got.Images, where))
	return -1
}

// relink points assets and the links in section text at masked copies.
func (r *redactor) relink(m map[string]any, slots []slot, as []map[string]any, moved map[string]string) {
	for _, a := range as {
		if f, ok := a["file"].(string); ok && moved[f] != "" {
			a["file"] = moved[f]
		}
	}
	for _, s := range slots {
		v := s.get()
		for from, to := range moved {
			v = strings.ReplaceAll(v, from, to)
		}
		if v != s.get() {
			s.set(v)
		}
	}
}

// drop leaves images out: their image links, then their assets and
// evidence entries. The links go first: slots point into the lists the
// second step shortens.
func (r *redactor) drop(m map[string]any, slots []slot) {
	isImage := func(am map[string]any) bool {
		mt, _ := am["media_type"].(string)
		img, _ := am["image"].(bool)
		return img || strings.HasPrefix(mt, "image/")
	}
	var files, refs []string
	for _, am := range assets(m) {
		if isImage(am) {
			if f, ok := am["file"].(string); ok && !slices.Contains(files, f) {
				files = append(files, f)
			}
			if ref, ok := am["ref"].(string); ok && !slices.Contains(refs, ref) {
				refs = append(refs, ref)
			}
		}
	}
	for _, f := range files {
		link := regexp.MustCompile(`!\[[^\]]*\]\(<?` + regexp.QuoteMeta(f) + `>?(?:\s+"[^"]*")?\)`)
		for _, s := range slots {
			if v := s.get(); strings.Contains(v, f) {
				s.set(link.ReplaceAllString(v, ""))
			}
		}
	}
	for _, list := range []string{"findings", "pages"} {
		items, _ := m[list].([]any)
		for _, it := range items {
			o, _ := it.(map[string]any)
			if as, ok := o["assets"].([]any); ok {
				o["assets"] = slices.DeleteFunc(slices.Clone(as), func(a any) bool { am, _ := a.(map[string]any); return isImage(am) })
			}
			if evs, ok := o["evidence"].([]any); ok {
				o["evidence"] = slices.DeleteFunc(slices.Clone(evs), func(e any) bool { s, _ := e.(string); return slices.Contains(refs, s) })
			}
		}
	}
}

func rule(c redact.Change) string {
	if c.Kind == redact.KindSecret {
		return c.Rule
	}
	return c.Kind
}

// summary is the run's one stderr line.
func (r *redactor) summary(cs []redact.Change, nSlots, images int, dir string) string {
	n := map[string]int{}
	inEvidence := 0
	for _, c := range cs {
		n[c.Kind]++
		if c.Kind == redact.KindSecret && c.Input >= nSlots {
			inEvidence++
		}
	}
	verb := "masked"
	if r.dryRun {
		verb = "would mask"
	}
	var parts []string
	for _, k := range []string{redact.KindSecret, redact.KindTerm, redact.KindHost} {
		if n[k] == 0 {
			continue
		}
		s := plural(n[k], k)
		if k == redact.KindSecret && inEvidence > 0 {
			s += fmt.Sprintf(" (%d in evidence)", inEvidence)
		}
		parts = append(parts, s)
	}
	line := verb + " nothing"
	if len(parts) > 0 {
		line = verb + " " + strings.Join(parts, ", ")
	}
	if images > 0 {
		state := "not checked, passed on"
		if r.dropImages {
			state = "left out"
		}
		line += fmt.Sprintf("; %s %s (images and other files report-redact can't read)", plural(images, "file"), state)
	}
	if dir != "" {
		line += "; masked evidence in " + dir
	}
	return line
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
