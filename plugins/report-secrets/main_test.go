package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astr4liteEx/report/sdk"

	leaks "github.com/astr4liteEx/prosecheck/secrets"
	"github.com/astr4liteEx/report-plugins/internal/reporttest"
)

// secrets runs report-secrets in a fixture copy with report.yaml's extra lines.
func secrets(t *testing.T, extra string, args ...string) (int, []sdk.Problem, string, string) {
	t.Helper()
	reporttest.ReportBin(t)
	reporttest.Backend(t, leaks.Backend)
	root := reporttest.Report(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if extra != "" {
		f, err := os.OpenFile(filepath.Join(root, "report.yaml"), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(extra)
		f.Close()
	}
	return runHere(t, args...)
}

func runHere(t *testing.T, args ...string) (int, []sdk.Problem, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), description(), args, &stdout, &stderr)
	var ps []sdk.Problem
	for l := range bytes.Lines(stdout.Bytes()) {
		var p sdk.Problem
		if json.Unmarshal(l, &p) == nil && p.Kind == sdk.KindProblem {
			ps = append(ps, p)
		}
	}
	return code, ps, stdout.String(), stderr.String()
}

func rules(ps []sdk.Problem) map[string]int {
	out := map[string]int{}
	for _, p := range ps {
		out[strings.TrimPrefix(p.Rule, "secrets/")+":"+string(p.Level)]++
	}
	return out
}

// No secret value reaches stdout or stderr, whatever the mode.
func TestNeverEchoes(t *testing.T) {
	planted := []string{"q7Rz2Xv9Lm4Tk8Wb3Np6Hd1Yc5Fj0Gs", "Pr0dPassw0rd!", "YWRtaW46UzNjcjN0UGFzcw==", "8846f7eaee8fb117ad06bdd830b7586c"}
	for _, args := range [][]string{nil, {"--hash"}} {
		_, _, stdout, stderr := secrets(t, "", args...)
		for _, s := range planted {
			if strings.Contains(stdout+stderr, s) {
				t.Errorf("%v printed a secret: %s", args, s)
			}
		}
	}
}

func TestAllowByHash(t *testing.T) {
	_, _, hashes, _ := secrets(t, "", "--hash", "P-001")
	hash := strings.Fields(hashes)[0]
	code, ps, _, stderr := runHereWith(t, "x-secrets:\n  allow:\n    - {sha256: "+hash+", note: the fixture's planted key}\n", "P-001")
	if code != 0 || len(ps) != 0 || !strings.Contains(stderr, "report-secrets: 1 secret allowed by report.yaml") {
		t.Errorf("exit %d, problems %v: %s", code, rules(ps), stderr)
	}
}

// runHereWith appends to report.yaml in the fixture copy secrets left us in.
func runHereWith(t *testing.T, extra string, args ...string) (int, []sdk.Problem, string, string) {
	t.Helper()
	f, err := os.OpenFile("report.yaml", os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(extra)
	f.Close()
	return runHere(t, args...)
}

func TestDisableAndLevels(t *testing.T) {
	code, ps, _, stderr := secrets(t, `x-secrets:
  disable: [generic-api-key, inlineAllow]
rules:
  secrets/kerberos-hash: warning
`)
	got := rules(ps)
	if code != 1 || got["generic-api-key:error"] != 0 || got["inlineAllow:warning"] != 0 || got["kerberos-hash:warning"] != 1 || got["ntlm-hash:error"] != 1 {
		t.Errorf("exit %d: %v", code, got)
	}
	if !strings.Contains(stderr, "2 rules disabled by report.yaml") {
		t.Errorf("notice: %s", stderr)
	}
}

func TestUnknownRule(t *testing.T) {
	code, _, _, stderr := secrets(t, "x-secrets:\n  disable: [generic-api-kee]\n")
	if code != 3 || !strings.Contains(stderr, "report.yaml: x-secrets.disable: no secret rule generic-api-kee") {
		t.Errorf("exit %d: %s", code, stderr)
	}
}

func TestEvidence(t *testing.T) {
	_, ps, _, stderr := secrets(t, "", "F-006")
	got := rules(ps)
	if got["ntlm-hash:error"] != 1 || got["netntlm-hash:error"] != 1 || got["kerberos-hash:error"] != 1 {
		t.Errorf("evidence secrets: %v", got)
	}
	if !strings.Contains(stderr, "1 image not scanned") {
		t.Errorf("no image notice: %s", stderr)
	}
	_, ps, _, _ = runHere(t, "--no-evidence", "F-006")
	for _, p := range ps {
		if strings.Contains(p.Path, "evidence/") {
			t.Errorf("--no-evidence scanned %s", p.Path)
		}
	}
	_, ps, _, _ = runHereWith(t, "x-secrets:\n  evidence: false\n", "F-006")
	for _, p := range ps {
		if strings.Contains(p.Path, "evidence/") {
			t.Errorf("evidence: false scanned %s", p.Path)
		}
	}
}

func TestEvidenceTooLarge(t *testing.T) {
	secrets(t, "", "F-006")
	big := filepath.Join("findings", "evidence", "F-006-capture.txt")
	f, err := os.OpenFile(big, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.Write(bytes.Repeat([]byte("nothing to see here\n"), MaxEvidence/20+1))
	f.Close()
	_, ps, _, _ := runHere(t, "F-006")
	got := rules(ps)
	if got["evidenceTooLarge:warning"] != 1 || got["ntlm-hash:error"] != 0 {
		t.Errorf("%v", got)
	}
}

func TestStrictAndClean(t *testing.T) {
	// F-001 has no secret: exit 0, nothing printed.
	if code, ps, _, _ := secrets(t, "", "F-001"); code != 0 || len(ps) != 0 {
		t.Errorf("clean finding: exit %d, %v", code, rules(ps))
	}
}
