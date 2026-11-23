# Test data

`report/` is the fixture every plugin's conformance run uses: rpt v0.2.0's own fixture (`testdata/fixture` in rpt) plus one page. Refresh it from rpt whenever the `rpt` pin in `versions` moves, keeping what is listed below.

Planted problems, which the golden files in `expect/` record:

- `findings/tls-weak.md`: targets `S-99`, which isn't in `scope.csv` (rpt validate, from rpt's fixture).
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

Add one finding per checker when a plugin needs more than this, and list it here.

`expect/<command>.jsonl` holds each plugin's golden output, sorted. Regenerate with `go run ./conformance -update` and review the diff.
