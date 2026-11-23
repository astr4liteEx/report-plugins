package rptplugins

import (
	"os"
	"regexp"
	"testing"
)

func TestVersionsParse(t *testing.T) {
	v := Pins()
	if !regexp.MustCompile(`^v\d+\.\d+\.\d+$`).MatchString(v.Repo) || !regexp.MustCompile(`^v\d+\.\d+\.\d+$`).MatchString(v.Rpt) {
		t.Errorf("versions: %+v", v)
	}
	for name, b := range v.Backends {
		for key, a := range b.Assets {
			if !regexp.MustCompile(`^(linux|darwin)/(amd64|arm64)$`).MatchString(key) {
				t.Errorf("%s: asset key %q isn't <linux|darwin>/<amd64|arm64>", name, key)
			}
			if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(a.SHA256) || a.URL == "" {
				t.Errorf("%s %s: needs a url and a sha256", name, key)
			}
		}
	}
}

// go.mod's rpt (its schemas, the sdk) must be the rpt the versions file pins.
func TestGoModMatchesPin(t *testing.T) {
	b, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	pin := Pins().Rpt
	for _, mod := range []string{"github.com/astr4liteEx/rpt", "github.com/astr4liteEx/rpt/sdk"} {
		re := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(mod) + `\s+(\S+)`)
		m := re.FindSubmatch(b)
		if m == nil {
			t.Errorf("go.mod doesn't require %s", mod)
			continue
		}
		if string(m[1]) != pin {
			t.Errorf("go.mod has %s %s; versions pins rpt %s", mod, m[1], pin)
		}
	}
}

func TestParseVersionsErrors(t *testing.T) {
	for _, bad := range []string{"rpt: v0.2.0\n", "rpt-plugins: v0.1.0\nrpt: v0.2.0\nbackends: {x: {}}\n", "::"} {
		if _, err := ParseVersions([]byte(bad)); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}
