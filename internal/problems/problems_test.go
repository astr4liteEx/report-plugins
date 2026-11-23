package problems

import (
	"bytes"
	"strings"
	"testing"

	"github.com/astr4liteEx/rpt/sdk"
)

func TestByteColumn(t *testing.T) {
	line := "héllo wörld"
	cases := []struct{ col, want int }{
		{1, 1},
		{2, 2},   // é starts at byte 2
		{3, 4},   // l after the two-byte é
		{8, 9},   // ö
		{9, 11},  // r after ö
		{12, 14}, // one past the end
		{13, 15},
	}
	for _, c := range cases {
		if got := ByteColumn(line, c.col); got != c.want {
			t.Errorf("ByteColumn(%q, %d) = %d, want %d", line, c.col, got, c.want)
		}
	}
}

func TestUTF16Column(t *testing.T) {
	line := "a😀b" // 😀 is two UTF-16 units and four bytes
	if got := UTF16Column(line, 4); got != 6 {
		t.Errorf("UTF16Column = %d, want 6 (b)", got)
	}
}

func TestOutRecordsAndText(t *testing.T) {
	var out, errOut bytes.Buffer
	o := New("lint", &out, &errOut)
	o.Add(sdk.Problem{Path: "findings/a.md", Line: 3, Column: 2, Rule: "lint/MD025", Level: sdk.Warning, Message: "two titles", Rev: "r1"})
	if code := o.Flush(); code != ExitOK {
		t.Fatalf("warnings only: exit %d, want 0", code)
	}
	want := `{"kind":"problem","path":"findings/a.md","line":3,"column":2,"rule":"lint/MD025","level":"warning","message":"two titles","command":"lint","rev":"r1"}` + "\n"
	if out.String() != want {
		t.Errorf("stdout\n got %s\nwant %s", out.String(), want)
	}
	if got := errOut.String(); got != "rpt-lint: findings/a.md:3:2: warning: two titles [lint/MD025]\n" {
		t.Errorf("stderr = %q", got)
	}
}

func TestExitCodes(t *testing.T) {
	warn := sdk.Problem{Path: "a", Rule: "x/y", Level: sdk.Warning, Message: "m"}
	errP := sdk.Problem{Path: "a", Rule: "x/y", Level: sdk.Error, Message: "m"}
	for _, c := range []struct {
		name   string
		strict bool
		ps     []sdk.Problem
		want   int
	}{
		{"none", false, nil, 0},
		{"warning", false, []sdk.Problem{warn}, 0},
		{"strict warning", true, []sdk.Problem{warn}, 1},
		{"error", false, []sdk.Problem{errP}, 1},
	} {
		o := New("x", &bytes.Buffer{}, &bytes.Buffer{})
		o.Strict = c.strict
		for _, p := range c.ps {
			o.Add(p)
		}
		if got := o.Flush(); got != c.want {
			t.Errorf("%s: exit %d, want %d", c.name, got, c.want)
		}
	}
}

func TestPassKeepsCommand(t *testing.T) {
	var out bytes.Buffer
	o := New("lint", &out, &bytes.Buffer{})
	o.Pass(sdk.Problem{Path: "", Rule: "exists", Level: sdk.Error, Message: "no F-009", Command: "finding"})
	if !strings.Contains(out.String(), `"command":"finding"`) {
		t.Errorf("command changed: %s", out.String())
	}
}

func TestFail(t *testing.T) {
	var errOut bytes.Buffer
	o := New("spag", &bytes.Buffer{}, &errOut)
	if code := o.Fail("harper-cli not found; run rpt plugins-setup backends"); code != 3 {
		t.Errorf("Fail = %d", code)
	}
	if errOut.String() != "rpt-spag: harper-cli not found; run rpt plugins-setup backends\n" {
		t.Errorf("stderr = %q", errOut.String())
	}
}
