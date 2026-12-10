package reportplugins

import (
	"os"
	"regexp"
	"testing"
)

func TestVersionsParse(t *testing.T) {
	v := Pins()
	if !regexp.MustCompile(`^v\d+\.\d+\.\d+$`).MatchString(v.Repo) || !regexp.MustCompile(`^v\d+\.\d+\.\d+$`).MatchString(v.Report) {
		t.Errorf("versions: %+v", v)
	}
}

// go.mod's report (its schemas, the sdk) must be the report the versions file pins.
func TestGoModMatchesPin(t *testing.T) {
	b, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	pin := Pins().Report
	for _, mod := range []string{"github.com/astr4liteEx/report", "github.com/astr4liteEx/report/sdk"} {
		re := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(mod) + `\s+(\S+)`)
		m := re.FindSubmatch(b)
		if m == nil {
			t.Errorf("go.mod doesn't require %s", mod)
			continue
		}
		if string(m[1]) != pin {
			t.Errorf("go.mod has %s %s; versions pins report %s", mod, m[1], pin)
		}
	}
}

func TestParseVersionsErrors(t *testing.T) {
	for _, bad := range []string{"report: v0.2.0\n", "::"} {
		if _, err := ParseVersions([]byte(bad)); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}
