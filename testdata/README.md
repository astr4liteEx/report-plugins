# Test data

`report/` is the fixture every plugin's conformance run uses: rpt v0.2.0's own fixture (`testdata/fixture` in rpt) plus one page. Refresh it from rpt whenever the `rpt` pin in `versions` moves, keeping what is listed below.

Planted problems, which the golden files in `expect/` record:

- `findings/tls-weak.md`: targets `S-99`, which isn't in `scope.csv` (rpt validate, from rpt's fixture).
- `pages/P-001-executive-summary.md`:
  - the typo "recieve" (spag);
  - "very unique" (style);
  - trailing spaces at the end of the first paragraph (lint);
  - a GitHub token, made up, in inline code (secrets, redact).

Add one finding per checker when a plugin needs more than this, and list it here.

`expect/<command>.jsonl` holds each plugin's golden output, sorted. Regenerate with `go run ./conformance -update` and review the diff.
