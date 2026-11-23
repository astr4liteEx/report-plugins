package leaks

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/astr4liteEx/rpt-plugins/internal/rpttest"
)

// Provider-style values are put together at run time, so the repository
// never holds a literal token a push-protection scanner would block.
var (
	ghToken  = "gh" + "p_" + "R8x2kT9vQm4LpZ7wYc3NbH6sJd1FgA0eXu5o"
	awsKeyID = "AK" + "IA" + "Z7QX4M2PLARTV3KD"
	awsKey   = "Kq8Zr2Lm4Tx7Wb3Np6Hd1Yc5Fj0Gs9Ve2Ua8Qi4B"
	jwt      = "eyJhbGciOiJIUzI1NiJ9" + ".eyJzdWIiOiJhZG1pbiIsInJvbGUiOiJhZG1pbiJ9" + ".c2lnbmF0dXJlX29mX3RoZV90b2tlbl9oZXJlXzEyMw"
)

func scan(t *testing.T, disabled []string, inputs ...string) []Leak {
	t.Helper()
	b := rpttest.Backend(t, Backend)
	var in [][]byte
	for _, s := range inputs {
		in = append(in, []byte(s))
	}
	ls, err := Scan(context.Background(), b, in, disabled)
	if err != nil {
		t.Fatal(err)
	}
	return ls
}

// at is the text a leak's span covers.
func at(input string, l Leak) string { return input[l.Start:l.End] }

func find(ls []Leak, rule string) *Leak {
	for i := range ls {
		if ls[i].Rule == rule || strings.Contains(strings.Join(ls[i].Others, ","), rule) {
			return &ls[i]
		}
	}
	return nil
}

func TestPlacesSecrets(t *testing.T) {
	prose := "Señor Müller — „ein Token“: " + ghToken + "\n"
	curl := "curl -u admin:S3cr3tPass https://10.0.0.5/\ncurl -H \"Authorization: Bearer " + jwt + "\" https://10.0.0.5/\n"
	encoded := "echo " + base64.StdEncoding.EncodeToString([]byte("export GITHUB_TOKEN="+ghToken)) + " | base64 -d\n"
	aws := "The key ID " + awsKeyID + " was in the log,\nwith aws_secret_access_key = " + awsKey + " beside it.\n"
	ls := scan(t, nil, prose, curl, encoded, aws)

	if l := find(ls, "github-pat"); l == nil || l.Input != 0 || at(prose, *l) != ghToken || l.Line != 1 || l.Column != strings.Index(prose, "gh")+1 {
		t.Errorf("token after non-ASCII text: %+v", l)
	}
	if l := find(ls, "curl-auth-user"); l == nil || at(curl, *l) != "admin:S3cr3tPass" || l.Line != 1 {
		t.Errorf("curl -u: %+v", l)
	}
	// One JWT, two rules: one leak, naming the other rule.
	var jwts []Leak
	for _, l := range ls {
		if l.Input == 1 && at(curl, l) == jwt {
			jwts = append(jwts, l)
		}
	}
	if len(jwts) != 1 || len(jwts[0].Others) == 0 || jwts[0].Line != 2 {
		t.Errorf("JWT: %+v", jwts)
	}
	// The decoded token: the span is the whole base64 word, which holds it.
	b64 := base64.StdEncoding.EncodeToString([]byte("export GITHUB_TOKEN=" + ghToken))
	var decoded []Leak
	for _, l := range ls {
		if l.Input == 2 {
			decoded = append(decoded, l)
		}
	}
	if len(decoded) != 1 || !decoded[0].Encoded || at(encoded, decoded[0]) != b64 || decoded[0].Secret != ghToken {
		t.Errorf("decoded secret: %+v", decoded)
	}
	if l := find(ls, "aws-access-token"); l == nil || at(aws, *l) != awsKeyID {
		t.Errorf("AWS key ID: %+v", l)
	}
	if l := find(ls, "aws-secret-access-key-alone"); l == nil || at(aws, *l) != awsKey || l.Line != 2 {
		t.Errorf("AWS secret key, which the default rules skip: %+v", l)
	}
}

func TestShippedRules(t *testing.T) {
	in := strings.Join([]string{
		"Administrator:500:aad3b435b51404eeaad3b435b51404ee:8846f7eaee8fb117ad06bdd830b7586c:::",
		"jsmith::ACME:1122334455667788:9F3A1C2B7D4E5F60718293A4B5C6D7E8:0101000000000000C0653150DE09D2010000000000000000",
		`curl -H "Authorization: Basic YWRtaW46UzNjcjN0UGFzcw==" https://10.0.0.5/`,
		"$krb5tgs$23$*svc_sql$ACME.LOCAL$MSSQLSvc/db01*$a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6$7f8e9d0c1b2a3948576a5b4c3d2e1f00aa",
		"$krb5asrep$23$jdoe@ACME.LOCAL:1a2b3c4d5e6f708192a3b4c5d6e7f809$aabbccddeeff00112233445566778899",
		"postgres://admin:Pr0dPassw0rd!@db.acme.local:5432/app",
	}, "\n") + "\n"
	ls := scan(t, nil, in)
	for rule, line := range map[string]int{"ntlm-hash": 1, "netntlm-hash": 2, "http-basic-auth": 3, "kerberos-hash": 4, "generic-credential-uri": 6} {
		l := find(ls, rule)
		if l == nil || l.Line != line {
			t.Errorf("%s: %+v", rule, l)
		}
	}
	if n := 0; true {
		for _, l := range ls {
			if l.Line == 4 || l.Line == 5 {
				n++
			}
		}
		if n != 2 {
			t.Errorf("want both Kerberos hashes, got %d", n)
		}
	}
	if l := find(ls, "generic-credential-uri"); l == nil || at(in, *l) != "Pr0dPassw0rd!" {
		t.Errorf("only the password is the secret: %+v", l)
	}
}

func TestAllowCommentsDontHide(t *testing.T) {
	in := "a token <!-- gitleaks:allow --> " + ghToken + "\nanother # betterleaks:allow\n"
	if find(scan(t, nil, in), "github-pat") == nil {
		t.Errorf("gitleaks:allow hid a secret")
	}
	if got := AllowMarkers([]byte(in)); len(got) != 2 || in[got[0]:got[0]+14] != "gitleaks:allow" {
		t.Errorf("markers: %v", got)
	}
}

func TestDisable(t *testing.T) {
	in := "During testing we found:\n`api_key = \"q7Rz2Xv9Lm4Tk8Wb3Np6Hd1Yc5Fj0Gs\"`.\n"
	if find(scan(t, nil, in), "generic-api-key") == nil {
		t.Fatalf("the fixture's key isn't found")
	}
	if ls := scan(t, []string{"generic-api-key"}, in); len(ls) != 0 {
		t.Errorf("disabled rule still reported: %+v", ls)
	}
	_, err := Scan(context.Background(), rpttest.Backend(t, Backend), [][]byte{[]byte(in)}, []string{"generic-api-kee"})
	if u, ok := errors.AsType[*UnknownRules](err); !ok || u.IDs[0] != "generic-api-kee" {
		t.Errorf("err = %v", err)
	}
}

func TestPreview(t *testing.T) {
	for secret, want := range map[string]string{
		awsKeyID:                 "AKIA…(20 chars)",
		"Pr0dPassw0rd!":          "(13 chars)",
		"ключ-секрет-0123456789": "ключ…(22 chars)",
	} {
		if got := Preview(secret); got != want {
			t.Errorf("Preview(%q) = %q, want %q", secret, got, want)
		}
	}
}

func TestLineCol(t *testing.T) {
	data := []byte("ab\ncdé\nf")
	for off, want := range map[int][2]int{0: {1, 1}, 3: {2, 1}, 7: {2, 5}, 8: {3, 1}} {
		if l, c := LineCol(data, off); l != want[0] || c != want[1] {
			t.Errorf("LineCol(%d) = %d:%d, want %v", off, l, c, want)
		}
	}
	if o, ok := offset(data, 2, 3); !ok || o != 5 {
		t.Errorf("offset(2,3) = %d %v", o, ok)
	}
}

func TestIsText(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	if IsText(png) || !IsText([]byte("GET / HTTP/1.1\r\nHost: x\r\n")) {
		t.Errorf("IsText")
	}
	long := []byte(strings.Repeat("a", 8191) + "é")
	if !IsText(long) {
		t.Errorf("a character cut at 8 KiB made text binary")
	}
}
