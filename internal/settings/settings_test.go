package settings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astr4liteEx/report/sdk"

	"github.com/astr4liteEx/report-plugins/internal/reporttest"
)

const schema = `{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "disable": {"type": "array", "items": {"type": "string"}},
    "enable": {"type": "array", "items": {"type": "string"}},
    "strict": {"type": "boolean"},
    "ignore": {"type": "array", "items": {
      "type": "object", "additionalProperties": false, "required": ["rule", "finding"],
      "properties": {"rule": {"type": "string"}, "finding": {"type": "string", "pattern": "^[FP]-[0-9]{3,}$"}, "text": {"type": "string"}}}},
    "dialect": {"enum": ["gb", "us"]},
    "words": {"type": "array", "items": {"type": "string"}}
  }
}`

type demo struct {
	Checker `json:",inline"`
	Dialect string   `json:"dialect"`
	Words   []string `json:"words"`
}

// setup makes a scratch report with report.yaml's extra lines and a user file.
func setup(t *testing.T, report, user string) string {
	t.Helper()
	reporttest.ReportBin(t)
	root := reporttest.Report(t)
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	if report != "" {
		f, err := os.OpenFile(filepath.Join(root, "report.yaml"), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(report)
		f.Close()
	}
	if user != "" {
		p := UserFile("demo")
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(user), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestLoadLayers(t *testing.T) {
	setup(t, "x-demo:\n  words: [nmap]\n  strict: true\nrules:\n  demo/SpellCheck: error\n", "dialect: us\nwords: [burp, metasploit]\n")
	v := demo{Dialect: "gb"}
	l, err := Load(context.Background(), "demo", []byte(schema), &v)
	if err != nil {
		t.Fatal(err)
	}
	if v.Dialect != "us" || !v.Strict || strings.Join(v.Words, ",") != "nmap" {
		t.Errorf("merged: %+v (the report's list replaces the user's)", v)
	}
	if len(l.Warnings) != 0 || l.Line == 0 || l.Rev == "" {
		t.Errorf("loaded: %+v", l)
	}
	if l.Rules["demo/SpellCheck"] != sdk.Error {
		t.Errorf("rules: %+v", l.Rules)
	}
}

func TestLoadDefaultsWithNoSection(t *testing.T) {
	setup(t, "", "")
	v := demo{Dialect: "gb"}
	l, err := Load(context.Background(), "demo", []byte(schema), &v)
	if err != nil || v.Dialect != "gb" || l.Line != 0 {
		t.Errorf("err %v, v %+v, l %+v", err, v, l)
	}
}

func TestUnknownKeyWarns(t *testing.T) {
	setup(t, "x-demo:\n  dialekt: gb\n", "wordz: [a]\n")
	v := demo{}
	l, err := Load(context.Background(), "demo", []byte(schema), &v)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(l.Warnings, "\n")
	for _, want := range []string{"unknown setting x-demo.dialekt in report.yaml; ignored", "unknown setting x-demo.wordz in " + UserFile("demo")} {
		if !strings.Contains(got, want) {
			t.Errorf("warnings %q lack %q", got, want)
		}
	}
}

func TestBadNamesTheFile(t *testing.T) {
	setup(t, "x-demo:\n  words: [nmap]\n", "dialect: us\n")
	l, err := Load(context.Background(), "demo", []byte(schema), &demo{})
	if err != nil {
		t.Fatal(err)
	}
	if u := l.Bad("no", "words", "0"); u.File != "report.yaml" || u.Key != "x-demo.words.0" {
		t.Errorf("report key: %+v", u)
	}
	if u := l.Bad("no", "dialect"); u.File != UserFile("demo") {
		t.Errorf("user key: %+v", u)
	}
}

func TestUnusableValue(t *testing.T) {
	for _, c := range []struct{ report, user, file, key string }{
		{"x-demo:\n  dialect: fr\n", "", "report.yaml", "x-demo.dialect"},
		{"", "strict: maybe\n", "user", "x-demo.strict"},
		{"x-demo:\n  ignore: [{rule: X, finding: nope}]\n", "", "report.yaml", "x-demo.ignore.0.finding"},
	} {
		setup(t, c.report, c.user)
		_, err := Load(context.Background(), "demo", []byte(schema), &demo{})
		u, ok := errors.AsType[*Unusable](err)
		if !ok {
			t.Errorf("%q/%q: err %v, want Unusable", c.report, c.user, err)
			continue
		}
		file := c.file
		if file == "user" {
			file = UserFile("demo")
		}
		if u.File != file || u.Key != c.key {
			t.Errorf("got %s %s (%s), want %s %s", u.File, u.Key, u.Problem, file, c.key)
		}
	}
}

func TestFilter(t *testing.T) {
	c := Checker{
		Disable: []string{"MD033", "MD041"},
		Enable:  []string{"lint/MD041"},
		Ignore: []Ignore{
			{Rule: "MD025", Finding: "F-001"},
			{Rule: "lint/MD009", Finding: "P-001", Text: "very unique"},
			{Rule: "MD009", Finding: "F-002"},
		},
	}
	ids := map[string]string{"findings/a.md": "F-001", "pages/p.md": "P-001"}
	ps := []sdk.Problem{
		{Path: "findings/a.md", Rule: "lint/MD033"},
		{Path: "findings/a.md", Rule: "lint/MD041"},
		{Path: "findings/a.md", Rule: "lint/MD025"},
		{Path: "pages/p.md", Rule: "lint/MD009", Line: 2},
		{Path: "pages/p.md", Rule: "lint/MD009", Line: 7},
	}
	span := func(p sdk.Problem) string {
		if p.Line == 2 {
			return "the design is very unique."
		}
		return "other"
	}
	kept, s := c.Filter("lint", ps, Context{ID: func(p string) string { return ids[p] }, Span: span})
	if len(kept) != 2 || kept[0].Rule != "lint/MD041" || kept[1].Line != 7 {
		t.Errorf("kept %+v", kept)
	}
	if s.Ignored != 2 || s.Disabled != 1 || s.Rules != 1 || len(s.Unused) != 1 || s.Unused[0].Finding != "F-002" {
		t.Errorf("summary %+v", s)
	}
	if n := s.Notice(); n != "2 problems ignored, 1 rule disabled by report.yaml" {
		t.Errorf("notice %q", n)
	}
	l := &Loaded{Command: "lint", Line: 9, Rev: "abc"}
	u := l.Unused(s)
	if len(u) != 1 || u[0].Rule != "lint/unusedIgnore" || u[0].Path != "report.yaml" || u[0].Line != 9 || u[0].Rev != "abc" || u[0].Level != sdk.Warning {
		t.Errorf("unused %+v", u)
	}
}

func TestLevels(t *testing.T) {
	l := &Loaded{Rules: map[string]sdk.Level{"lint/MD033": sdk.Error}}
	ps := []sdk.Problem{{Rule: "lint/MD033", Level: sdk.Warning}, {Rule: "lint/MD025", Level: sdk.Warning}}
	l.Levels(ps)
	if ps[0].Level != sdk.Error || ps[1].Level != sdk.Warning {
		t.Errorf("%+v", ps)
	}
}
