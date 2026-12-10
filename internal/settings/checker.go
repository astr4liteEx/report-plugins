package settings

import (
	"fmt"
	"slices"
	"strings"

	"github.com/astr4liteEx/report/sdk"
)

// Checker holds the keys every checker's x-<command> section shares. Embed
// it in the plugin's settings struct (json's embedding is by `json:",inline"`).
// Rules are named short, as the backend names them (MD033), or in full
// (lint/MD033).
type Checker struct {
	Disable []string `json:"disable,omitzero"`
	Enable  []string `json:"enable,omitzero"`
	Strict  bool     `json:"strict,omitzero"`
	Ignore  []Ignore `json:"ignore,omitzero"`
}

// Ignore silences one rule in one finding or page, and only where the
// problem's text holds Text, when given. It never names a line, so it
// survives edits.
type Ignore struct {
	Rule    string `json:"rule"`
	Finding string `json:"finding"` // a finding or page ID
	Text    string `json:"text,omitzero"`
}

// short is rule without the command/ prefix.
func short(command, rule string) string {
	return strings.TrimPrefix(rule, command+"/")
}

// Disabled reports whether rule (short or full) is turned off: in Disable
// and not turned back on by Enable.
func (c Checker) Disabled(command, rule string) bool {
	r := short(command, rule)
	has := func(list []string) bool {
		return slices.ContainsFunc(list, func(s string) bool { return short(command, s) == r })
	}
	return has(c.Disable) && !has(c.Enable)
}

// Context tells Filter what a problem is about.
type Context struct {
	// ID is the finding or page ID of the file at a problem's path.
	ID func(path string) string
	// Span is the text a problem points at (its span, else its line), for
	// an Ignore's Text; nil when the plugin has none.
	Span func(sdk.Problem) string
}

// Summary is what Filter took out.
type Summary struct {
	Ignored  int      // problems an ignore entry matched
	Disabled int      // problems of disabled rules
	Rules    int      // rules disabled by the settings
	Unused   []Ignore // entries that matched nothing
}

// Notice is the stderr line about suppressions, or "" when there were
// none: "4 problems ignored, 1 rule disabled by report.yaml".
func (s Summary) Notice() string {
	var parts []string
	if s.Ignored > 0 {
		parts = append(parts, plural(s.Ignored, "problem")+" ignored")
	}
	if s.Rules > 0 {
		parts = append(parts, plural(s.Rules, "rule")+" disabled")
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ", ") + " by " + ReportFile
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// Filter drops the problems of disabled rules and those an ignore entry
// matches, and says what it dropped.
func (c Checker) Filter(command string, ps []sdk.Problem, cx Context) ([]sdk.Problem, Summary) {
	var s Summary
	for _, r := range c.Disable {
		if c.Disabled(command, r) {
			s.Rules++
		}
	}
	used := make([]bool, len(c.Ignore))
	var kept []sdk.Problem
	for _, p := range ps {
		if c.Disabled(command, p.Rule) {
			s.Disabled++
			continue
		}
		matched := false
		for i, ig := range c.Ignore {
			if short(command, ig.Rule) != short(command, p.Rule) || cx.ID == nil || cx.ID(p.Path) != ig.Finding {
				continue
			}
			if ig.Text != "" && (cx.Span == nil || !strings.Contains(cx.Span(p), ig.Text)) {
				continue
			}
			used[i], matched = true, true
		}
		if matched {
			s.Ignored++
			continue
		}
		kept = append(kept, p)
	}
	for i, ig := range c.Ignore {
		if !used[i] {
			s.Unused = append(s.Unused, ig)
		}
	}
	return kept, s
}

// Unused is the <command>/unusedIgnore warning for each ignore entry that
// matched nothing, at the x-<command> line of report.yaml.
func (l *Loaded) Unused(s Summary) []sdk.Problem {
	var out []sdk.Problem
	for _, ig := range s.Unused {
		msg := fmt.Sprintf("ignore entry {rule: %s, finding: %s", ig.Rule, ig.Finding)
		if ig.Text != "" {
			msg += fmt.Sprintf(", text: %q", ig.Text)
		}
		out = append(out, sdk.Problem{
			Path:    ReportFile,
			Line:    l.Line,
			Rule:    l.Command + "/unusedIgnore",
			Level:   sdk.Warning,
			Message: msg + "} matches no problem",
			Rev:     l.Rev,
		})
	}
	return out
}

// Levels sets each problem's level from report.yaml's rules:, where it names
// the problem's rule. Call it after the plugin's own defaults.
func (l *Loaded) Levels(ps []sdk.Problem) {
	for i := range ps {
		if lv, ok := l.Rules[ps[i].Rule]; ok {
			ps[i].Level = lv
		}
	}
}
