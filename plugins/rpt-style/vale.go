package main

import (
	"embed"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/astr4liteEx/rpt-plugins/internal/settings"
)

// shipped holds the built-in rpt style, which every run stages.
//
//go:embed styles
var shipped embed.FS

const shippedStyle = "rpt"

// userStyles is where a user's or team's Vale style folders live:
// $XDG_CONFIG_HOME/rpt/plugins/style/styles/<Name>/.
func userStyles() string {
	return filepath.Join(filepath.Dir(settings.UserFile(command)), "styles")
}

// stageStyles writes the styles in use into dir/styles: the shipped rpt
// style from the binary, the others copied from the user's styles folder.
// It returns each style's rule names (Style.Rule).
func stageStyles(dir string, styles []string) (map[string][]string, error) {
	out := map[string][]string{}
	root := filepath.Join(dir, "styles")
	for _, name := range styles {
		dst := filepath.Join(root, name)
		var src fs.FS
		if name == shippedStyle {
			sub, err := fs.Sub(shipped, "styles/"+shippedStyle)
			if err != nil {
				return nil, err
			}
			src = sub
		} else {
			src = os.DirFS(filepath.Join(userStyles(), name))
		}
		if err := os.CopyFS(dst, src); err != nil {
			return nil, fmt.Errorf("copying style %s: %w", name, err)
		}
		rules, err := fs.Glob(src, "*.yml")
		if err != nil {
			return nil, err
		}
		for _, r := range rules {
			out[name] = append(out[name], name+"."+strings.TrimSuffix(r, ".yml"))
		}
	}
	return out, nil
}

// checkStyles is the first style the settings name that rpt-style can't
// use, as an unusable setting: one with no folder, or a user folder named
// like the shipped style (the shipped one always wins, so say so).
func checkStyles(l *settings.Loaded, styles []string) (string, error) {
	notice := ""
	for i, name := range styles {
		if name == shippedStyle {
			if st, err := os.Stat(filepath.Join(userStyles(), name)); err == nil && st.IsDir() {
				notice = fmt.Sprintf("ignored %s: rpt is the shipped style; give yours another name", filepath.Join(userStyles(), name))
			}
			continue
		}
		st, err := os.Stat(filepath.Join(userStyles(), name))
		if err != nil || !st.IsDir() {
			return "", l.Bad(fmt.Sprintf("no style %s in %s", name, userStyles()), "styles", fmt.Sprint(i))
		}
	}
	return notice, nil
}

// ruleID is a rule as Vale names it: rpt.Terms for style/rpt.Terms.
func ruleID(s string) string {
	return strings.TrimPrefix(s, command+"/")
}

// valeINI is the run's whole Vale config: only the staged styles, title
// as the one frontmatter key checked, code skipped, and a line per rule
// the settings turn off (NO) or back on (YES).
func valeINI(styles []string, minLevel string, c config) string {
	var b strings.Builder
	b.WriteString("# Written by rpt-style for one run.\n")
	b.WriteString("StylesPath = styles\n")
	fmt.Fprintf(&b, "MinAlertLevel = %s\n", minLevel)
	b.WriteString("IgnoredScopes = ~text.frontmatter.title, code, tt\n\n")
	b.WriteString("[*.md]\n")
	fmt.Fprintf(&b, "BasedOnStyles = %s\n", strings.Join(styles, ", "))
	var lines []string
	for _, r := range c.Disable {
		if c.Disabled(command, r) {
			lines = append(lines, ruleID(r)+" = NO")
		}
	}
	for _, r := range c.Enable {
		lines = append(lines, ruleID(r)+" = YES")
	}
	slices.Sort(lines)
	for _, l := range slices.Compact(lines) {
		b.WriteString(l + "\n")
	}
	return b.String()
}

// unknownRules are the disable and enable entries that aren't a rule of a
// style in use, by setting key.
func unknownRules(c config, rules map[string][]string) (string, []string) {
	known := map[string]bool{}
	for _, rs := range rules {
		for _, r := range rs {
			known[r] = true
		}
	}
	for _, list := range []struct {
		key   string
		rules []string
	}{{"disable", c.Disable}, {"enable", c.Enable}} {
		var bad []string
		for _, r := range list.rules {
			if !known[ruleID(r)] {
				bad = append(bad, ruleID(r))
			}
		}
		if len(bad) > 0 {
			return list.key, bad
		}
	}
	return "", nil
}

// alert is one entry of Vale's --output=JSON, which is keyed by the path as
// given and leaves out files with no alerts.
type alert struct {
	Check       string   `json:"Check"`
	Message     string   `json:"Message"`
	Severity    string   `json:"Severity"`
	Match       string   `json:"Match"`
	Line        int      `json:"Line"`
	Span        []int    `json:"Span"` // [start, end], 1-based, inclusive, in code points
	Suggestions []string `json:"Suggestions"`
}

func parseVale(stdout []byte) (map[string][]alert, error) {
	out := map[string][]alert{}
	if err := json.Unmarshal(stdout, &out); err != nil {
		return nil, fmt.Errorf("vale wrote output rpt-style can't read: %v", err)
	}
	return out, nil
}

// valeError is the JSON error Vale writes on stderr for a config problem.
type valeError struct {
	Text string `json:"Text"`
	Code string `json:"Code"`
}

func valeFailure(stderr []byte) string {
	var e valeError
	if json.Unmarshal(stderr, &e) == nil && e.Text != "" {
		return e.Code + " " + e.Text
	}
	return firstLine(stderr)
}
