# report-secrets

`report secrets` finds secrets in a report's findings, pages and text evidence: API keys, tokens, passwords in URLs, password hashes. It reports each as an **error**, so a check or an export gate stops before a report with a live credential goes to a client. It is a checker: report-tui's `c` runs it and lists its problems in the Problems panel.

It never prints a secret. Messages show a masked preview (`q7Rz…(31 chars)`, or only the length for a short secret), and the allow list holds hashes.

## Backend

report-secrets wraps [betterleaks](https://github.com/betterleaks/betterleaks) **1.10.1** (MIT licence), pinned in the [prosecheck](https://github.com/astr4liteEx/prosecheck) tool's `versions` file. The checking itself is prosecheck' (`prosecheck lint`, `spell`, `style`, `secrets`); this plugin reads the report through report and applies its `x-` settings. It brings about 470 maintained rules, exact positions, and decoding of base64 and URL-encoded secrets, all offline in a fraction of a second. A home-grown rule set would have to be kept up by hand. report-secrets moves to betterleaks v2 once it is stable and passes the same tests.

report-plugins adds rules for what pentest reports hold and the defaults miss (`secrets.toml` in prosecheck' `secrets` package):

| Rule | Finds |
| --- | --- |
| `ntlm-hash` | NTLM hashes in pwdump or secretsdump form (`user:rid:lm:nt:::`) |
| `netntlm-hash` | captured NetNTLMv1/v2 responses (`user::domain:challenge:…`) |
| `kerberos-hash` | Kerberoast and AS-REP roast hashes (`$krb5tgs$`, `$krb5asrep$`) |
| `http-basic-auth` | `Authorization: Basic …` credentials |
| `aws-secret-access-key-alone` | an AWS secret access key without its key ID nearby |

The files are copied to a throwaway folder and scanned there, so a `.gitleaksignore` or `.betterleaks.toml` in the report, and `GITLEAKS_*` or `BETTERLEAKS_*` variables, never apply. Live checking of secrets against their services stays off: nothing leaves the machine.

## Install

```sh
report plugins-setup backends
```

This (or `prosecheck setup`, which is the same) downloads betterleaks, checks its sha256 against the pin, and installs it in `~/.local/share/prosecheck/backends/betterleaks-1.10.1/`. report-secrets looks for it in `$PROSECHECK_BACKENDS`, then that folder, then `PATH`. A betterleaks from `PATH` whose version differs from the pin gives a `secrets/backendVersion` warning problem naming its path and version; `--strict` fails on it.

## Usage

```text
report secrets [<id>...] [--no-evidence] [--hash] [--strict]
```

- With no IDs, it scans every finding and page and their evidence. With IDs (`F-001`, `P-002`), only those and their evidence.
- `--no-evidence` scans only the finding and page files.
- `--hash` prints one line per secret instead of problems: its SHA-256, place, rule and preview. Copy a hash into the allow list to accept that value.
- `--strict` makes warnings set exit code 1 too.

On a terminal, problems print as a table. In a pipe they are JSON Lines `problem` records, with one line per problem on stderr.

report-tui's `c` runs `report secrets` with every other checker. The shipped export chain runs it as a gate: an error stops the export.

## What it scans

| Scanned | Not scanned |
| --- | --- |
| finding and page files whole: frontmatter, every section, code blocks | images (no OCR), and other binary files |
| text evidence the findings and pages link, up to 10 MiB each | `scope.csv` and `report.yaml` |

Stderr counts the images it skipped. Text evidence over 10 MiB gets the warning `secrets/evidenceTooLarge`: check it by hand.

## Accepting a value

A report sometimes shows a credential on purpose: a documented test key, or a value that's already rotated. Accept it by hash, never by value, file or line:

```sh
report secrets --hash F-003
```

```yaml
x-secrets:
  allow:
    - {sha256: 9ef15db3b42472e0bce408e6b21ca21946f67a297c0da7fa815dade125b208ac, note: rotated 2026-11-20}
```

The same value is then accepted wherever it appears, and stderr counts it: `report-secrets: 1 secret allowed by report.yaml`. There is no `ignore` key: its text would hold the secret.

A `gitleaks:allow` or `betterleaks:allow` comment does nothing in report-secrets: the secret is still reported, and the comment gets the warning `secrets/inlineAllow`.

## Settings

Settings live under `x-secrets` in the report's `report.yaml`, or in `~/.config/report/plugins/secrets/config.yaml` for every report. The report's value replaces the user's, key by key, so keep a report's hashes in the report. `report validate` checks `x-secrets` against report-secrets' schema.

| Key | Type | Default | Flag | Meaning |
| --- | --- | --- | --- | --- |
| `allow` | list of `{sha256, note?}` | `[]` | | Values to accept, by hash |
| `evidence` | boolean | `true` | `--no-evidence` (when false) | Scan text evidence |
| `disable` | list of rules | `[]` | | Rules to turn off, by betterleaks rule ID (`generic-api-key`) or report-secrets' own (`inlineAllow`) |
| `enable` | list of rules | `[]` | | Rules to turn back on |
| `strict` | boolean | `false` | `--strict` | Warnings make the exit code 1 |

An unknown key in the user file gives a warning. A bad value, or a rule in `disable` that doesn't exist, stops the run with exit 3 naming the file and key.

## Problems

Rules are betterleaks' rule IDs, prefixed `secrets/` (`secrets/github-pat`, `secrets/generic-api-key`), plus report-secrets' own `secrets/inlineAllow` and `secrets/evidenceTooLarge` (warnings). Every secret is an **error**. To lower one for a report, use `rules:` in `report.yaml`:

```yaml
rules:
  secrets/generic-api-key: warning
```

The position is the secret itself, not the text around it: for `curl -u admin:pass`, the `admin:pass`. For a secret found by decoding base64 or URL encoding, it is the whole encoded text. One secret matched by several rules is one problem, whose message names the other rules. Columns are bytes, as report counts them.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | No secrets (warnings don't count unless strict) |
| 1 | A secret, or a warning with `--strict` or `strict: true` |
| 2 | Unknown flag |
| 3 | Couldn't run: no report, betterleaks missing or failing, or an unusable setting |

A finding report can't read is skipped with a notice on stderr; `report validate` reports it.

## Limits

- Detection is pattern-based: a secret in an unusual shape can be missed, and some matches aren't secrets (accept those by hash). It is a safety net, not a guarantee.
- Images aren't scanned. A screenshot of a token goes unnoticed.
- Linux is tested. The darwin builds are provided but untested. Windows isn't supported.
