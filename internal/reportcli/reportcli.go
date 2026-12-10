// Package reportcli is how a plugin reads the report: a thin layer over
// sdk.Call for the read commands every plugin uses.
package reportcli

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/astr4liteEx/report/sdk"
)

// Failed is an report command that couldn't give an answer: report missing, no
// report found, output that isn't records. A plugin exits 3 on it.
type Failed struct {
	Args []string
	Code int
	Why  string
}

func (e *Failed) Error() string {
	return fmt.Sprintf("report %s: %s", strings.Join(e.Args, " "), e.Why)
}

// call runs report and turns anything but exit 0 or 1 into a Failed.
func call(ctx context.Context, args ...string) (sdk.Result, error) {
	res, err := sdk.Call(ctx, nil, args...)
	if err != nil {
		return res, &Failed{Args: args, Code: -1, Why: err.Error()}
	}
	// Exit 1 is an answer only when it comes with problem records (an
	// unknown ID, a broken file); bare exit 1 is report failing, such as no
	// report found.
	if res.Code > 1 || (res.Code == 1 && len(res.Problems()) == 0) {
		return res, &Failed{Args: args, Code: res.Code, Why: firstLine(res.Stderr, fmt.Sprintf("exited %d", res.Code))}
	}
	return res, nil
}

func firstLine(s, fallback string) string {
	for l := range strings.Lines(s) {
		if l = strings.TrimSpace(l); l != "" {
			return strings.TrimPrefix(l, "report: ")
		}
	}
	return fallback
}

// decode reads every record of kind in res.
func decode[T any](res sdk.Result, kind string) ([]T, error) {
	var out []T
	for _, rec := range res.Records {
		if rec.Kind != kind {
			continue
		}
		var v T
		if err := json.Unmarshal(rec.Raw, &v); err != nil {
			return nil, fmt.Errorf("line %d: %w", rec.Line, err)
		}
		out = append(out, v)
	}
	return out, nil
}

// Items are the findings and pages a checker works on.
type Items struct {
	Findings []sdk.Finding
	Pages    []sdk.Page
	// Skipped are the files report couldn't read (rule readable). report validate
	// reports them, so a checker skips them with a notice and doesn't emit
	// them again.
	Skipped []sdk.Problem
	// Missing are IDs report doesn't know (rule exists): pass them on.
	Missing []sdk.Problem
}

// Files are the absolute paths of the items' files, findings first.
func (it Items) Files() []string {
	var out []string
	for _, f := range it.Findings {
		if f.Lines != nil {
			out = append(out, f.Lines.File)
		}
	}
	for _, p := range it.Pages {
		if p.Lines != nil {
			out = append(out, p.Lines.File)
		}
	}
	return out
}

// Read gets findings and pages with --lines: those ids names (F- and P-),
// or every finding and page when there are none.
func Read(ctx context.Context, ids ...string) (Items, error) {
	var fids, pids []string
	for _, id := range ids {
		if strings.HasPrefix(id, "P-") {
			pids = append(pids, id)
		} else {
			fids = append(fids, id)
		}
	}
	var it Items
	all := len(ids) == 0
	if all || len(fids) > 0 {
		res, err := call(ctx, append([]string{"finding", "get", "--json", "--lines"}, fids...)...)
		if err != nil {
			return it, err
		}
		if it.Findings, err = decode[sdk.Finding](res, sdk.KindFinding); err != nil {
			return it, &Failed{Args: []string{"finding", "get"}, Why: err.Error()}
		}
		it.sortProblems(res)
	}
	if all || len(pids) > 0 {
		res, err := call(ctx, append([]string{"page", "get", "--json", "--lines"}, pids...)...)
		if err != nil {
			return it, err
		}
		if it.Pages, err = decode[sdk.Page](res, sdk.KindPage); err != nil {
			return it, &Failed{Args: []string{"page", "get"}, Why: err.Error()}
		}
		it.sortProblems(res)
	}
	return it, nil
}

func (it *Items) sortProblems(res sdk.Result) {
	for _, p := range res.Problems() {
		switch p.Rule {
		case "readable":
			it.Skipped = append(it.Skipped, p)
		default:
			it.Missing = append(it.Missing, p)
		}
	}
}

// Config is report.yaml as in effect, with --lines.
func Config(ctx context.Context) (sdk.Config, error) {
	res, err := call(ctx, "config", "get", "--json", "--lines")
	if err != nil {
		return sdk.Config{}, err
	}
	cs, err := decode[sdk.Config](res, sdk.KindConfig)
	if err != nil || len(cs) == 0 {
		why := "no config record"
		if ps := res.Problems(); len(ps) > 0 {
			why = ps[0].Message
		} else if err != nil {
			why = err.Error()
		}
		return sdk.Config{}, &Failed{Args: []string{"config", "get"}, Code: res.Code, Why: why}
	}
	return cs[0], nil
}

// Root is the report's root folder (report ls --current).
func Root(ctx context.Context) (string, error) {
	res, err := call(ctx, "ls", "--current", "--json")
	if err != nil {
		return "", err
	}
	ls, err := decode[sdk.Location](res, sdk.KindLocation)
	if err != nil || len(ls) == 0 || res.Code != 0 {
		return "", &Failed{Args: []string{"ls", "--current"}, Code: res.Code, Why: firstLine(res.Stderr, "no report found")}
	}
	return ls[0].Path, nil
}

// Evidence lists the evidence references of the findings and pages ids
// names, or of every one.
func Evidence(ctx context.Context, ids ...string) ([]sdk.Evidence, error) {
	res, err := call(ctx, append([]string{"evidence", "get", "--json"}, ids...)...)
	if err != nil {
		return nil, err
	}
	ev, err := decode[sdk.Evidence](res, sdk.KindEvidence)
	if err != nil {
		return nil, &Failed{Args: []string{"evidence", "get"}, Why: err.Error()}
	}
	return ev, nil
}

// Rel is file relative to root, slash-separated, as problem.path wants it.
// A file outside root keeps its absolute path.
func Rel(root, file string) string {
	rel, err := filepath.Rel(root, file)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(file)
	}
	return filepath.ToSlash(rel)
}

// IsFailed reports whether err is a Failed, which a plugin turns into exit 3.
func IsFailed(err error) bool {
	_, ok := errors.AsType[*Failed](err)
	return ok
}
