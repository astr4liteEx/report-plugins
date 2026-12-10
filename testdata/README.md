# Test data

`report/` is the fixture every plugin's conformance run uses: report v0.2.0's own fixture (`testdata/fixture` in report) plus one page. Refresh it from report whenever the `report` pin in `versions` moves, keeping what is listed below.

Planted problems, which the golden files in `expect/` record:

- `findings/tls-weak.md`: targets `S-99`, which isn't in `scope.csv` (report validate, from report's fixture).
- `pages/P-001-executive-summary.md`:
  - the typo "recieve" (spag);
  - "very unique" (style);
  - trailing spaces at the end of the first paragraph (lint);
  - a made-up API key in inline code (secrets, redact). It's a generic
    `api_key = "…"` assignment rather than a provider token such as `ghp_…`,
    so GitHub's push protection doesn't block pushes of the fixture.

- `findings/weak-password.md` (F-004, spag): "pasword" in the title and in the
  image caption, "screan" in the caption. Its body is clean but full of what
  the shipped word list and the hostname filter must accept: `SSO`, `nmap`,
  `SSRF`, `IDOR`, `ffuf`, `OWASP ASVS`, and `sso.acme-web01.acme.local`. It
  is lint-clean.

- `findings/github-token.md` (F-005, style): "Github" and Title Case in the
  title, "pen test", "Github", "Javascript" and "SQLi" in prose, a
  "click here" link (lint's MD059 flags it too), the heading
  `## Proof of Concept`, and "Github" in the caption. What must stay quiet:
  `github.com` in prose, the URLs, the `github-cli` code span, and the
  correct "GitHub Actions". Harper's OrthographicConsistency also flags
  "Github" and "Javascript" (spag).

- `findings/cleartext-credentials.md` (F-006, secrets and redact): HTTP Basic
  credentials in an `http` fence, a database URL with a password in inline
  code, and a `gitleaks:allow` comment (which must hide nothing). Its text
  evidence `evidence/F-006-capture.txt` (CRLF) holds a NetNTLMv2 response,
  an NTLM hash and a Kerberoast hash. Its "screenshot" is a text placeholder
  named `.png`, which report calls an image, so it isn't scanned. Every value
  is made up. Provider tokens (GitHub, AWS and the like) are kept out of the
  fixture so GitHub's push protection doesn't block it;
  prosecheck' `secrets/secrets_test.go` builds those at run time.

Add one finding per checker when a plugin needs more than this, and list it here.

`expect/<command>.jsonl` holds each plugin's golden output, sorted. Regenerate with `go run ./conformance -update` and review the diff.
