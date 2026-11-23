// Package leaks is rpt-plugins' betterleaks adapter, shared by rpt-secrets
// and rpt-redact. It stages the texts to scan as neutral files in a
// throwaway folder (so no .gitleaksignore, .betterleaks.toml or
// GITLEAKS_*/BETTERLEAKS_* variable applies), runs betterleaks once with
// the default rules plus the shipped secrets.toml, places each secret
// exactly (the secret inside the match, or the encoded span when the secret
// was decoded), and merges findings of one secret by several rules.
//
// A Leak holds the secret itself, for hashing and masking. Never print it:
// use Preview.
package leaks

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/astr4liteEx/rpt-plugins/internal/backend"
)

// Backend is the backend's name in the versions file.
const Backend = "betterleaks"

//go:embed secrets.toml
var shippedRules string

// Config is the betterleaks config for a run: the default rules less those
// disabled, then the shipped rules.
func Config(disabled []string) string {
	var b strings.Builder
	b.WriteString("title = 'rpt-plugins'\n\n[extend]\nuseDefault = true\ndisabledRules = [")
	for i, r := range disabled {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(strconv.Quote(r))
	}
	b.WriteString("]\n\n")
	b.WriteString(shippedRules)
	return b.String()
}

// Leak is one secret in one input.
type Leak struct {
	Input int    // the index of the input it's in
	Rule  string // the betterleaks rule
	// Others are the other rules that matched the same secret.
	Others []string
	// Start and End are the secret's byte offsets in the input, End
	// exclusive. For a decoded secret they cover the whole encoded span.
	Start, End int
	// Line, Column, EndLine and EndColumn place [Start, End): 1-based,
	// columns in bytes, EndColumn inclusive.
	Line, Column, EndLine, EndColumn int
	// Secret is the secret as betterleaks gives it: decoded text for an
	// encoded one. Hash it or mask it; never print it.
	Secret string
	// Encoded is set when the secret was decoded from base64, percent
	// encoding or the like, so the span is the encoded text.
	Encoded bool
}

// UnknownRules is a run whose disabled rules aren't betterleaks or shipped
// rules.
type UnknownRules struct{ IDs []string }

func (e *UnknownRules) Error() string {
	return "no secret rule " + strings.Join(e.IDs, ", ")
}

// Scan finds the secrets in inputs with one betterleaks call. disabled are
// rule IDs to turn off.
func Scan(ctx context.Context, b *backend.Backend, inputs [][]byte, disabled []string) ([]Leak, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	cfg := Config(disabled)
	res, err := b.Run(ctx, backend.Opts{
		Args: []string{
			"dir", "scan", "--config", "secrets.toml",
			"--report-format", "json", "--report-path", "-",
			"--no-banner", "--no-color", "--exit-code", "0",
			"--max-decode-depth", "5",
			// A gitleaks:allow or betterleaks:allow comment in a report
			// must not hide a secret; rpt-secrets flags the comments.
			"--ignore-gitleaks-allow",
		},
		Stage: func(dir string) error {
			if err := os.WriteFile(filepath.Join(dir, "secrets.toml"), []byte(cfg), 0o600); err != nil {
				return err
			}
			scan := filepath.Join(dir, "scan")
			if err := os.Mkdir(scan, 0o700); err != nil {
				return err
			}
			for i, in := range inputs {
				// Neutral names: betterleaks skips some paths by name
				// (lock files, .pdf and the like).
				if err := os.WriteFile(filepath.Join(scan, strconv.Itoa(i)+".txt"), in, 0o600); err != nil {
					return err
				}
			}
			return nil
		},
	})
	if err != nil {
		return nil, err
	}
	stderr := ansi.ReplaceAll(res.Stderr, nil)
	if ids := unknownRules(stderr); len(ids) > 0 {
		return nil, &UnknownRules{IDs: ids}
	}
	if res.Code != 0 {
		return nil, fmt.Errorf("betterleaks failed (exit %d): %s", res.Code, lastLine(stderr))
	}
	return parse(res.Stdout, inputs)
}

// finding is one entry of betterleaks' JSON report.
type finding struct {
	RuleID      string   `json:"RuleID"`
	StartLine   int      `json:"StartLine"`
	EndLine     int      `json:"EndLine"`
	StartColumn int      `json:"StartColumn"`
	EndColumn   int      `json:"EndColumn"`
	Match       string   `json:"Match"`
	Secret      string   `json:"Secret"`
	File        string   `json:"File"`
	Tags        []string `json:"Tags"`
}

func parse(stdout []byte, inputs [][]byte) ([]Leak, error) {
	var fs []finding
	if err := json.Unmarshal(stdout, &fs); err != nil {
		return nil, fmt.Errorf("betterleaks wrote output rpt-plugins can't read: %v", err)
	}
	var out []Leak
	for _, f := range fs {
		name := strings.TrimSuffix(filepath.Base(f.File), ".txt")
		i, err := strconv.Atoi(name)
		if err != nil || i < 0 || i >= len(inputs) {
			return nil, fmt.Errorf("betterleaks reported %s, which wasn't staged", f.File)
		}
		l, ok := place(inputs[i], f)
		if !ok {
			return nil, fmt.Errorf("betterleaks placed a %s secret at %d:%d, outside input %d", f.RuleID, f.StartLine, f.StartColumn, i)
		}
		l.Input = i
		out = append(out, l)
	}
	return merge(out), nil
}

// place finds the secret in the input: Secret inside Match where Match is
// in the file as written, else (decoded secrets) the whole reported span.
func place(data []byte, f finding) (Leak, bool) {
	l := Leak{Rule: f.RuleID, Secret: f.Secret}
	for _, t := range f.Tags {
		if strings.HasPrefix(t, "decoded:") {
			l.Encoded = true
		}
	}
	start, ok := offset(data, f.StartLine, f.StartColumn)
	if !ok {
		return l, false
	}
	end, ok := offset(data, f.EndLine, f.EndColumn)
	if !ok {
		return l, false
	}
	end++ // EndColumn is inclusive
	l.Start, l.End = start, end
	if !l.Encoded && f.Secret != "" && bytes.HasPrefix(data[start:], []byte(f.Match)) {
		if i := strings.Index(f.Match, f.Secret); i >= 0 {
			l.Start, l.End = start+i, start+i+len(f.Secret)
		}
	}
	l.Line, l.Column = LineCol(data, l.Start)
	l.EndLine, l.EndColumn = LineCol(data, l.End-1)
	return l, true
}

// offset is the byte offset of 1-based line and byte column, which may be
// one past the line's end.
func offset(data []byte, line, col int) (int, bool) {
	if line < 1 || col < 1 {
		return 0, false
	}
	off := 0
	for n := 1; n < line; n++ {
		i := bytes.IndexByte(data[off:], '\n')
		if i < 0 {
			return 0, false
		}
		off += i + 1
	}
	off += col - 1
	return off, off <= len(data)
}

// LineCol is the 1-based line and byte column of offset off in data.
func LineCol(data []byte, off int) (int, int) {
	off = min(max(off, 0), len(data))
	line := 1 + bytes.Count(data[:off], []byte("\n"))
	return line, off - (bytes.LastIndexByte(data[:off], '\n') + 1) + 1
}

// merge keeps one Leak per input and span: the first rule by name, with
// the rest in Others. Leaks come out by input, then position.
func merge(ls []Leak) []Leak {
	slices.SortFunc(ls, func(a, b Leak) int {
		if a.Input != b.Input {
			return a.Input - b.Input
		}
		if a.Start != b.Start {
			return a.Start - b.Start
		}
		if a.End != b.End {
			return a.End - b.End
		}
		return strings.Compare(a.Rule, b.Rule)
	})
	var out []Leak
	for _, l := range ls {
		if n := len(out); n > 0 && out[n-1].Input == l.Input && out[n-1].Start == l.Start && out[n-1].End == l.End {
			if l.Rule != out[n-1].Rule && !slices.Contains(out[n-1].Others, l.Rule) {
				out[n-1].Others = append(out[n-1].Others, l.Rule)
			}
			continue
		}
		out = append(out, l)
	}
	return out
}

var (
	ansi        = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	unknownRule = regexp.MustCompile(`Disabled rule doesn't exist in extended config\..*?rule-id=(\S+)`)
)

func unknownRules(stderr []byte) []string {
	var out []string
	for _, m := range unknownRule.FindAllSubmatch(stderr, -1) {
		out = append(out, string(m[1]))
	}
	return out
}

func lastLine(b []byte) string {
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// Hash is the SHA-256 of a secret, hex: what an allow list holds instead of
// the value.
func Hash(secret string) string {
	s := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(s[:])
}

// Preview shows a secret without giving it away: its first four characters
// and its length for a long one ("AKIA…(20 chars)"), only the length for a
// short one, where four characters would be a good part of it.
func Preview(secret string) string {
	n := utf8.RuneCountInString(secret)
	if n < 16 {
		return fmt.Sprintf("(%d chars)", n)
	}
	r := []rune(secret)
	return fmt.Sprintf("%s…(%d chars)", strings.ReplaceAll(string(r[:4]), "\n", " "), n)
}

// AllowMarkers are the byte offsets of every gitleaks:allow and
// betterleaks:allow comment in data, which betterleaks would honour on its
// own and rpt-plugins never does.
func AllowMarkers(data []byte) []int {
	var out []int
	for _, m := range allowMarker.FindAllIndex(data, -1) {
		out = append(out, m[0])
	}
	return out
}

var allowMarker = regexp.MustCompile(`(?i)\b(?:gitleaks|betterleaks):allow\b`)

// IsText reports whether data looks like text worth scanning: valid UTF-8
// with no NUL bytes, judged on its first 8 KiB. Images and other binaries
// aren't.
func IsText(data []byte) bool {
	head := data[:min(len(data), 8192)]
	if bytes.IndexByte(head, 0) >= 0 {
		return false
	}
	// A multi-byte character may be cut at the 8 KiB mark.
	for i := 0; i < 3 && len(head) > 0 && !utf8.Valid(head); i++ {
		head = head[:len(head)-1]
	}
	return utf8.Valid(head)
}
