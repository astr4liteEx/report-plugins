<div align="center">

# report-plugins

**Stock plugins for [report](https://github.com/astr4liteEx/report): lint, spelling, style and secret checks, redaction, screenshots and a Markdown renderer**

[![CI](https://github.com/astr4liteEx/report-plugins/actions/workflows/ci.yml/badge.svg)](https://github.com/astr4liteEx/report-plugins/actions/workflows/ci.yml)
![Go 1.27](https://img.shields.io/badge/go-1.27-00ADD8?logo=go&logoColor=white)
![Linux](https://img.shields.io/badge/platform-linux-lightgrey)
[![License: MIT](https://img.shields.io/badge/license-MIT-yellow.svg)](LICENSE)

[Overview](#overview) • [Install](#install) • [Quick start](#quick-start) • [Plugins](#plugins) • [report-tui chains](#report-tui-chains) • [Settings](#settings) • [Development](#development)

</div>

## Overview

report keeps a penetration test report as a plain folder of Markdown findings and pages, and leaves everything beyond the format to plugins. This repo holds the plugins most reports need before they go out: checks that catch typos, messy Markdown, house-style slips and leaked secrets, a way to share a report with its secrets masked, screenshots from the clipboard, and a renderer.

- **Wrapped, not rewritten.** The checkers wrap proven tools ([rumdl](https://github.com/rvben/rumdl), [Harper](https://github.com/Automattic/harper), [Vale](https://vale.sh), [betterleaks](https://github.com/betterleaks/betterleaks)) and turn their output into report problems with file, line and column. The checking itself lives in the [prosecheck](https://github.com/astr4liteEx/prosecheck) tool, which also works on text that isn't in a report.
- **Offline.** Nothing touches the network except `report plugins-setup`, which downloads the pinned backends once and checks their sha256.
- **Changes go through report.** A plugin that changes a report does it with report's write commands and `--if-rev`, so it never breaks a file or overwrites an edit.
- **Fits report-tui.** The checkers fill [report-tui](https://github.com/astr4liteEx/report-tui)'s Problems panel on `c`, and six ready-made chains add checks, screenshots and exports to its palette.

## Install

You need a current [report](https://github.com/astr4liteEx/report) (report kind schema 3, report format 2; the plugins declare the exact kinds they depend on). A newer report that changes a required kind hides these plugins from `report help` until a release here supports it; running one still warns and continues, and `report check` reports an incompatible expected checker as an error.

**From a local archive:** build `report-plugins_<version>_linux_<arch>.tar.gz`
(`amd64` or `arm64`) and `SHA256SUMS` with `scripts/release.sh --snapshot`, then
put the `report-*` programs on your `PATH`. Nothing is tagged or published in
the checkout-only phase:

```sh
sha256sum --check --ignore-missing SHA256SUMS
tar xzf report-plugins_v0.1.0_linux_amd64.tar.gz
install report-plugins_v0.1.0_linux_amd64/report-* ~/.local/bin/
```

**From a workspace** (Go 1.27): this module builds only with sibling checkouts of `report`, `report/sdk`, `prosecheck` and `chainkit`; its `go.mod` has relative `replace` lines and its `go.work` names those folders. The module is not published for a self-contained `go install` outside that workspace. In that workspace, `scripts/install.sh` builds every plugin into `~/.local/bin`, or `$PREFIX/bin`, or a folder you pass. Name plugins after the folder to install only those:

```sh
scripts/install.sh
scripts/install.sh ~/bin lint spag
```

There is no published module, `go install` path or release archive URL yet;
this project is checkout-only until a named external consumer needs one.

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

## Plugins

| Command | Role | What it does |
| --- | --- | --- |
| [`report lint`](plugins/report-lint) | checker | Lints findings and pages as Markdown with rumdl |
| [`report spag`](plugins/report-spag) | checker | Spelling and grammar with Harper, with a pentest word list and hostname-aware spelling |
| [`report style`](plugins/report-style) | checker | Wording and house style with Vale: sentence-case headings, product names, pentest terms; team styles optional |
| [`report secrets`](plugins/report-secrets) | checker | Secrets in findings, pages and text evidence with betterleaks, plus NTLM, Kerberos and Basic-auth rules |
| [`report check`](plugins/report-check) | | Runs `report validate` and every checker plugin, merges their problems, one exit code |
| [`report redact`](plugins/report-redact) | filter | Masks secrets, and optionally client names and hosts, in an assembled report and its text evidence |
| [`report screenshot`](plugins/report-screenshot) | sink | Adds an image from a file or the clipboard to a finding or page, captioned and linked |
| [`report render-md`](plugins/report-render-md) | renderer | Renders an assembled report as a portable, lint-clean `report.md` with its evidence |
| [`report plugins-setup`](plugins/report-plugins-setup) | | Downloads the pinned backends and installs the report-tui chains |

Each plugin's README covers its flags, settings, rule names and exit codes. Every plugin answers `--help` and `--describe`, and completes its arguments through report.

## report-tui chains

`report plugins-setup chains` installs six chains for report-tui's palette: `check-finding` and `check-page` (every checker on the selection), `add-screenshot` and `add-page-screenshot`, `export-report` (gated by `report check`) and `export-redacted`. See [chains/README.md](chains/README.md) for what each asks for and how to bind a key.

## Settings

Plugins keep their settings in the report's `report.yaml` under `x-<command>`, and for every report in `~/.config/report/plugins/<command>/config.yaml`:

```sh
report config set x-spag.dialect us
report config set x-lint.disable '[MD033]'
report config set x-check.checkers '[lint, secrets]'
```

`report validate` checks each `x-<command>` section against the plugin's schema, so a typo is an error. Raise or lower a rule's level with `rules:` in `report.yaml` (`report config set rules.spag/SpellCheck error`).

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
