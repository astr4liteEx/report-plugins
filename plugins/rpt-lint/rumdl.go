package main

import (
	"bufio"
	"bytes"
	"encoding/json/v2"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/astr4liteEx/rpt-plugins/internal/settings"
)

// shippedOff are the rules rpt-lint turns off, because they fight rpt's
// format or pentest content: MD013 line length, MD014 `$` commands without
// output, MD036 bold step labels, MD040 fences without a language (raw
// pastes), MD041 and MD043 (rpt's frontmatter and section headings).
// enable turns one back on.
var shippedOff = []string{"MD013", "MD014", "MD036", "MD040", "MD041", "MD043"}

// rumdlArgs are the flags every call passes: no cache in the report, only
// the staged config (never a .rumdl.toml near the files), absolute paths
// out, no code-block tools (they run other programs), and an option rumdl
// doesn't know is an error rather than a warning it works around.
var rumdlArgs = []string{
	"check", "--no-cache", "--config", "rumdl.toml", "--show-full-path",
	"--no-code-block-tools", "--deny-config-warnings",
}

// ruleID is a rule as rumdl names it: MD033 for md033 or lint/MD033.
func ruleID(s string) string {
	return strings.ToUpper(strings.TrimPrefix(s, command+"/"))
}

// disabledRules are the shipped-off rules and the settings' disable list,
// less those enable turns back on, sorted.
func disabledRules(c config) []string {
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

// rumdlConfig is the rumdl.toml for the settings: the disabled rules, then a
// table per rule in options.
func rumdlConfig(l *settings.Loaded, c config) (string, error) {
	var b strings.Builder
	b.WriteString("# Written by rpt-lint for one run.\n[global]\ndisable = ")
	writeValue(&b, toAny(disabledRules(c)))
	b.WriteString("\n")
	for _, rule := range slices.Sorted(mapKeys(c.Options)) {
		fmt.Fprintf(&b, "\n[%s]\n", rule)
		opts := c.Options[rule]
		for _, k := range slices.Sorted(mapKeys(opts)) {
			b.WriteString(tomlKey(k) + " = ")
			if err := writeValue(&b, opts[k]); err != nil {
				return "", l.Bad(err.Error(), "options", rule, k)
			}
			b.WriteString("\n")
		}
	}
	return b.String(), nil
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func toAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

var bareKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func tomlKey(k string) string {
	if bareKey.MatchString(k) {
		return k
	}
	q, _ := json.Marshal(k)
	return string(q)
}

// writeValue writes v, a value decoded from JSON, as TOML.
func writeValue(b *strings.Builder, v any) error {
	switch t := v.(type) {
	case string:
		q, err := json.Marshal(t)
		if err != nil {
			return err
		}
		b.Write(q)
	case bool:
		b.WriteString(strconv.FormatBool(t))
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1<<53 {
			b.WriteString(strconv.FormatInt(int64(t), 10))
		} else {
			b.WriteString(strconv.FormatFloat(t, 'g', -1, 64))
		}
	case []any:
		b.WriteString("[")
		for i, e := range t {
			if i > 0 {
				b.WriteString(", ")
			}
			if err := writeValue(b, e); err != nil {
				return err
			}
		}
		b.WriteString("]")
	case map[string]any:
		b.WriteString("{")
		for i, k := range slices.Sorted(mapKeys(t)) {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(tomlKey(k) + " = ")
			if err := writeValue(b, t[k]); err != nil {
				return err
			}
		}
		b.WriteString("}")
	case nil:
		return fmt.Errorf("null isn't a rumdl option value")
	default:
		return fmt.Errorf("%T isn't a rumdl option value", v)
	}
	return nil
}

// hit is one line of rumdl's json-lines output.
type hit struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Rule     string `json:"rule"`
	Message  string `json:"message"`
	Severity string `json:"severity"`
}

func parseHits(stdout []byte) ([]hit, error) {
	var out []hit
	sc := bufio.NewScanner(bytes.NewReader(stdout))
	sc.Buffer(nil, 1<<24)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var h hit
		if err := json.Unmarshal(line, &h); err != nil {
			return nil, fmt.Errorf("rumdl wrote a line rpt-lint can't read: %.80s", line)
		}
		out = append(out, h)
	}
	return out, sc.Err()
}

// The settings rumdl rejects, from its "[config warning]" lines.
var (
	unknownOption = regexp.MustCompile(`Unknown option for rule (MD\d+): (\S+)`)
	typeMismatch  = regexp.MustCompile(`Type mismatch for (MD\d+)\.(\S+?):`)
	unknownRule   = regexp.MustCompile(`Unknown rule in (global\.(?:disable|enable)|[^:]+): (\S+)`)
)

// configProblem is the setting behind rumdl's first config warning, or nil
// when stderr has none. rumdl validates option names and types, which the
// schema leaves open.
func configProblem(l *settings.Loaded, stderr []byte) *settings.Unusable {
	for line := range strings.Lines(string(stderr)) {
		msg, ok := strings.CutPrefix(strings.TrimSpace(line), "[config warning] ")
		if !ok {
			continue
		}
		if m := unknownOption.FindStringSubmatch(msg); m != nil {
			return l.Bad("rumdl has no option "+m[2]+" for "+m[1], "options", m[1], m[2])
		}
		if m := typeMismatch.FindStringSubmatch(msg); m != nil {
			return l.Bad(strings.TrimSpace(msg[len(m[0]):]), "options", m[1], m[2])
		}
		if m := unknownRule.FindStringSubmatch(msg); m != nil {
			if strings.HasPrefix(m[1], "global.") {
				return l.Bad("rumdl has no rule "+m[2], strings.TrimPrefix(m[1], "global."))
			}
			return l.Bad("rumdl has no rule "+m[2], "options", m[2])
		}
		return l.Bad(msg, "options")
	}
	return nil
}

// diffBlocks are the per-file unified diffs in rumdl's --diff output, keyed
// by the path in their header; issue lines and the summary are left out.
func diffBlocks(stdout []byte) map[string][]string {
	out := map[string][]string{}
	var cur string
	lines := strings.Split(string(stdout), "\n")
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if p, ok := strings.CutPrefix(l, "--- "); ok && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "+++ ") {
			cur = p
			i++
			continue
		}
		if cur != "" && l != "" && strings.ContainsRune(" +-@\\", rune(l[0])) {
			out[cur] = append(out[cur], l)
			continue
		}
		cur = ""
	}
	return out
}
