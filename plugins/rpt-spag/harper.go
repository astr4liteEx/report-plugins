package main

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// shippedOff are the Harper rules rpt-spag turns off: UseTitleCase (rpt's
// headings are sentence case on purpose) and SentenceCapitalization (the
// dots in hostnames, and lowercase tool names, read as sentence ends).
// enable turns one back on.
var shippedOff = []string{"SentenceCapitalization", "UseTitleCase"}

//go:embed words.txt
var shippedWords string

// ruleID is a rule as Harper names it: SpellCheck for spag/SpellCheck.
func ruleID(s string) string {
	return strings.TrimPrefix(s, command+"/")
}

// ignoredRules are the shipped-off rules and the settings' disable list,
// less those enable turns back on, sorted: Harper's --ignore.
func ignoredRules(c config) []string {
	on := map[string]bool{}
	for _, r := range c.Enable {
		on[ruleID(r)] = true
	}
	var out []string
	for _, r := range append(slices.Clone(shippedOff), c.Disable...) {
		if r = ruleID(r); !on[r] && !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	slices.Sort(out)
	return out
}

// wordList is Harper's user dictionary: the shipped list, then the
// settings' words, then the flags', one token per line. Comments and blank
// lines go, and each entry is trimmed: Harper takes a whole line as the
// word.
func wordList(lists ...[]string) string {
	var b strings.Builder
	seen := map[string]bool{}
	add := func(w string) {
		w = strings.TrimSpace(w)
		if w == "" || strings.HasPrefix(w, "#") || seen[w] {
			return
		}
		seen[w] = true
		b.WriteString(w + "\n")
	}
	for l := range strings.Lines(shippedWords) {
		add(l)
	}
	for _, list := range lists {
		for _, w := range list {
			add(w)
		}
	}
	return b.String()
}

// harperFile is one entry of Harper's --format json array; the array is in
// input order, and file holds only the base name.
type harperFile struct {
	File  string       `json:"file"`
	Lints []harperLint `json:"lints"`
}

type harperLint struct {
	Rule        string   `json:"rule"`
	Line        int      `json:"line"`
	Column      int      `json:"column"` // 1-based, in code points
	Message     string   `json:"message"`
	Suggestions []string `json:"suggestions"`
	MatchedText string   `json:"matched_text"`
}

func parseHarper(stdout []byte, inputs int) ([]harperFile, error) {
	var out []harperFile
	if err := json.Unmarshal(stdout, &out); err != nil {
		return nil, fmt.Errorf("harper-cli wrote output rpt-spag can't read: %v", err)
	}
	if len(out) != inputs {
		return nil, fmt.Errorf("harper-cli answered for %d files, not %d", len(out), inputs)
	}
	return out, nil
}

var replaceWith = regexp.MustCompile(`^Replace with: “(.*)”$`)

// suggestions are the replacements in Harper's display strings ("Replace
// with: “receive”"); its other kinds (removals, insertions) aren't
// replacement text, so they go.
func suggestions(ss []string) []string {
	var out []string
	for _, s := range ss {
		if m := replaceWith.FindStringSubmatch(s); m != nil {
			out = append(out, m[1])
		}
	}
	return out
}

var unknownRule = regexp.MustCompile(`Cannot disable unknown rule '([^']*)'`)

// unknownRules are the rules Harper's stderr says --ignore named but it
// doesn't have.
func unknownRules(stderr []byte) []string {
	var out []string
	for _, m := range unknownRule.FindAllSubmatch(stderr, -1) {
		out = append(out, string(m[1]))
	}
	return out
}

var (
	dottedName = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)+$`)
	// hostTrim is what can sit around a hostname or URL in prose.
	hostTrim = "()[]{}<>\"'`,;:!?.*_"
)

// inHostname reports whether the bytes from col (1-based) for n bytes sit
// inside a hostname, IP or URL: the whitespace-separated token around them,
// stripped of surrounding punctuation, holds "://" or is a dotted name.
// Harper splits acme-web01.acme.local into words and flags web01.
func inHostname(line string, col, n int) bool {
	start, end := col-1, col-1+n
	if start < 0 || end > len(line) {
		return false
	}
	for start > 0 && !isSpace(line[start-1]) {
		start--
	}
	for end < len(line) && !isSpace(line[end]) {
		end++
	}
	tok := strings.Trim(line[start:end], hostTrim)
	return strings.Contains(tok, "://") || dottedName.MatchString(tok)
}

func isSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\r' || b == '\n' }
