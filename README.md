<div align="center">

# report-plugins

**Stock plugins for [report](https://github.com/astr4liteEx/report): lint, spelling, style and secret checks, redaction, screenshots and a Markdown renderer**

[![CI](https://github.com/astr4liteEx/report-plugins/actions/workflows/ci.yml/badge.svg)](https://github.com/astr4liteEx/report-plugins/actions/workflows/ci.yml)
![Go 1.27](https://img.shields.io/badge/go-1.27-00ADD8?logo=go&logoColor=white)
![Linux amd64/arm64](https://img.shields.io/badge/platform-linux%20amd64%20%7C%20arm64-lightgrey)
[![License: MIT](https://img.shields.io/badge/license-MIT-yellow.svg)](LICENSE)

[Overview](#overview) • [Install](#install) • [Quick start](#quick-start) • [Commands](#commands) • [Records](#records) • [Extensions](#extensions) • [Settings](#settings) • [Exit codes](#exit-codes) • [Recipes](#recipes) • [Development](#development) • [License](#license)

</div>

## Overview

report keeps a penetration test report as a plain folder of Markdown findings and pages, and leaves everything beyond the format to plugins. This repo holds the plugins most reports need before they go out: checks that catch typos, messy Markdown, house-style slips and leaked secrets, a way to share a report with its secrets masked, screenshots from the clipboard, and a renderer.

- **Wrapped, not rewritten.** The checkers wrap proven tools ([rumdl](https://github.com/rvben/rumdl), [Harper](https://github.com/Automattic/harper), [Vale](https://vale.sh), [betterleaks](https://github.com/betterleaks/betterleaks)) and turn their output into report problems with file, line and column. The checking itself lives in the [prosecheck](https://github.com/astr4liteEx/prosecheck) tool, which also works on text that isn't in a report.
- **Offline.** Nothing touches the network except `report plugins-setup`, which downloads the pinned backends once and checks their sha256.
- **Changes go through report.** A plugin that changes a report does it with report's write commands and `--if-rev`, so it never breaks a file or overwrites an edit.
- **Fits report-tui.** The checkers fill [report-tui](https://github.com/astr4liteEx/report-tui)'s Problems panel on `c`, and six ready-made chains add checks, screenshots and exports to its palette.

## Install

This release is `v0.2.0`. You need a current [report](https://github.com/astr4liteEx/report) (report kind schema 3, report format 2; the plugins declare the exact kinds they depend on). A newer report that changes a required kind hides these plugins from `report help` until a release here supports it; running one still warns and continues, and `report check` reports an incompatible expected checker as an error.

**From a release archive:** download `report-plugins_0.2.0_linux_amd64.tar.gz` (or `report-plugins_0.2.0_linux_arm64.tar.gz`) and `SHA256SUMS`, check the checksum, extract the archive and run its installer:

```sh
sha256sum --check --ignore-missing SHA256SUMS
tar xzf report-plugins_0.2.0_linux_amd64.tar.gz
sh report-plugins_0.2.0_linux_amd64/install.sh --bin-dir ~/.local/bin
```

**From a workspace** (Go 1.27): the module builds beside sibling checkouts of `report`, `report/sdk`, `prosecheck` and `chainkit`; its `go.mod` has relative `replace` lines and its `go.work` names those folders. Use the release archive outside that workspace. In the workspace, `scripts/install.sh` builds every plugin into `~/.local/bin`, or `$PREFIX/bin`, or a folder you pass. Name plugins after the folder to install only those:

```sh
scripts/install.sh
scripts/install.sh ~/bin lint spag
```

Part of the [suite](https://github.com/astr4liteEx/suite); once the first release is published, install it with `suite install report-plugins`.

**Then fetch the backends and install the chains:**

```sh
report plugins-setup
```

This downloads rumdl, harper-cli, Vale and betterleaks at their pinned versions into `~/.local/share/prosecheck/backends/`, checking each sha256, and writes the report-tui chains to `~/.config/report-tui/chains.d/report-plugins.yaml`. The plugins look for a backend in `$PROSECHECK_BACKENDS`, then that folder, then `PATH`. A checker whose backend is missing exits 3 and says to run this command. A backend found elsewhere whose version differs from the pin gives a `<command>/backendVersion` warning problem naming its path and version; the checkers' `--strict` fails on it.

> [!IMPORTANT]
> The plugins are developed and tested on Linux, and releases are Linux only.

## Quick start

On a report (the [`testdata/report`](testdata/report) fixture here has a problem planted for each checker):

```sh
cd my-report

report lint                 # Markdown problems, as warnings
report spag                 # spelling and grammar (en-GB by default)
report style                # wording and house style
report secrets              # anything that looks like a secret, as errors
report check                # report validate and every checker at once; exits 1 on any error

report screenshot F-003 --caption "Login bypass" --clipboard     # or a file instead of --clipboard

report assemble | report render-md --out ../share --client "Acme Ltd"
report assemble | report redact --hosts | report render-md --out ../share-redacted
```

`report check` is the gate before an export: run it in CI, or let the `export-report` chain run it for you. It requires the four stock checkers by default, so a missing or incompatible one stops the gate; set `x-check.checkers` to require a different set. It is a set of independent reads, not a snapshot: a report edited during the run can give a mixed verdict. Each checker prints a table on a terminal and JSON Lines `problem` records in a pipe, and exits 0 for warnings only, 1 for any error and 3 when it couldn't check.

## Commands

| Command | Reads | Does |
| --- | --- | --- |
| [`report lint`](plugins/report-lint) | findings and pages as Markdown | Lints with rumdl and writes `lint/<rule>` problems. |
| [`report spag`](plugins/report-spag) | findings, pages and text evidence | Checks spelling and grammar with Harper, with a pentest word list and hostname-aware spelling. |
| [`report style`](plugins/report-style) | findings and pages | Checks wording and house style with Vale: sentence-case headings, product names and pentest terms. |
| [`report secrets`](plugins/report-secrets) | findings, pages and text evidence | Finds keys, tokens, passwords in URLs and password hashes with betterleaks, plus NTLM, Kerberos and Basic-auth rules. |
| [`report check`](plugins/report-check) | a report | Runs `report validate` and every expected checker, merges their problems and returns one exit code. |
| [`report redact`](plugins/report-redact) | an assembled report and its text evidence | Masks secrets, and optionally client names and hosts, and passes the records on. |
| [`report screenshot`](plugins/report-screenshot) | an image file or the clipboard | Adds a captioned, linked image to a finding or page through report. |
| [`report render-md`](plugins/report-render-md) | an assembled report | Writes a portable, lint-clean `report.md` and its evidence. |
| [`report plugins-setup`](plugins/report-plugins-setup) | the pinned versions | Downloads the backends and installs the report-tui chains. |

Each plugin's README covers its flags, settings, rule names and exit codes. Every plugin answers `--help` and `--describe`, and completes its arguments through report.

## Records

The plugins use report's [record protocol](https://github.com/astr4liteEx/report/blob/main/docs/plugin-protocol.md). A checker reads the records report gives it, writes one `problem` record per finding, and passes the records it read through unchanged. A sink reads records and changes the report only through report's write commands. A filter reads records and writes records.

```json
{"kind":"problem","path":"findings/F-001-sql-injection-in-login.md","line":12,"column":70,"rule":"style/report.ClickHere","level":"warning","message":"Avoid 'click here' as link text","command":"report-style","schema_version":1}
```

`path` is relative to the report; `line` and `column` point into it. `rule` is the checker's name and the rule id, `level` is `error` or `warning`, and `command` names the plugin that found it. A record without a version is read as the historical shape. A line that is not a record is reported as an `input` problem and dropped.

## Extensions

Every plugin is an executable named `report-<command>` on `PATH`; report passes it the arguments and, in a terminal, renders its records as tables. A plugin can be written in any language that reads and writes JSON Lines, and can declare its `requires`, `roles`, `input` and `output` through `--describe`. The [plugin protocol](https://github.com/astr4liteEx/report/blob/main/docs/plugin-protocol.md) and [plugin guide](https://github.com/astr4liteEx/report/blob/main/docs/plugin-guide.md) define the contract.

The same repo ships report-tui chains. `report plugins-setup chains` installs six chains for report-tui's palette: `check-finding` and `check-page` (every checker on the selection), `add-screenshot` and `add-page-screenshot`, `export-report` (gated by `report check`) and `export-redacted`. A pack declares `format: 1` and `requires.report_tui: ">=0.3.0 <1.0.0"`. See [chains/README.md](chains/README.md) for what each asks for and how to bind a key.

## Settings

Plugins keep their settings in the report's `report.yaml` under `x-<command>`, and for every report in `~/.config/report/plugins/<command>/config.yaml`:

```yaml
rules:
  lint/MD033: error
x-spag:
  dialect: gb
x-lint:
  disable: [MD033]
x-check:
  checkers: [lint, secrets]
```

`report validate` checks each `x-<command>` section against the plugin's schema, so a typo is an error. Raise or lower a rule's level with `rules:` in `report.yaml`:

```sh
report config set x-spag.dialect us
report config set x-lint.disable '[MD033]'
report config set x-check.checkers '[lint, secrets]'
report config set rules.spag/SpellCheck error
```

## Exit codes

The same codes run across the plugins:

| Code | Meaning |
| --- | --- |
| 0 | Done, with no errors; warnings do not count unless the checker runs strict. |
| 1 | An error-level problem, a warning under `--strict` or `strict: true`, or a write report refused. |
| 2 | Usage error: an unknown flag or argument, or a bad selection. |
| 3 | Couldn't check or run: a missing or failing backend, an unusable setting, or an unreadable input. |

`report check` returns the worst result of the commands it runs. A checker that cannot run does not stop the others: their problems are reported, and the run exits 3. Each plugin's README has its own table where the detail differs.

## Recipes

**Gate a report in CI.** `report check` validates the report and runs the stock checkers, so a secret or an error-level rule stops the build:

```sh
report check
```

**Check one finding while writing it.** Every checker takes a finding ID, and `--strict` makes warnings fail:

```sh
report lint F-001 --strict
report spag F-001
```

**Export with secrets masked.** Assemble the report, redact it, then render it outside the report folder:

```sh
report assemble | report redact --hosts --term "Acme Ltd" | report render-md --out ~/share/acme-redacted
```

**Install the chains and bind one.** `report plugins-setup chains` writes the pack; bind a chain in report-tui's `config.yaml`:

```yaml
chains:
  check-finding:
    key: ctrl-k
    needs: finding
    steps:
      - { run: 'report lint "$REPORT_FINDING_ID"', allow_failure: true }
      - { run: 'report spag "$REPORT_FINDING_ID"', allow_failure: true }
```

## Development

```sh
scripts/check.sh            # what CI runs: gofmt, vet, tests and the conformance harness
scripts/check.sh -update    # rewrite the golden files in testdata/expect; review the diff
scripts/release.sh --snapshot
```

`scripts/check.sh` builds the pinned report into `.cache/bin` and fetches the pinned backends into `.cache/data`. The conformance harness (`go run ./conformance`) builds every plugin, runs it in a sandbox against `testdata/report`, and holds it to report's plugin protocol, its `--describe`, its golden output and its exit codes, then runs every chain's steps. See [CONTRIBUTING.md](CONTRIBUTING.md).

Versions are pinned in one place each: report and this repo's own version in [`versions`](versions), the backends in the prosecheck tool's `versions` file. The whole repo shares one version and one release.

## License

[MIT](LICENSE). The backends keep their own licences: rumdl, Vale and betterleaks are MIT, Harper is Apache-2.0.
