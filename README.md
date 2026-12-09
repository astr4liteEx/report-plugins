<div align="center">

# rpt-plugins

**Stock plugins for [rpt](https://github.com/astr4liteEx/rpt): lint, spelling, style and secret checks, redaction, screenshots and a Markdown renderer**

[![CI](https://github.com/astr4liteEx/rpt-plugins/actions/workflows/ci.yml/badge.svg)](https://github.com/astr4liteEx/rpt-plugins/actions/workflows/ci.yml)
![Go 1.27](https://img.shields.io/badge/go-1.27-00ADD8?logo=go&logoColor=white)
![Linux | macOS](https://img.shields.io/badge/platform-linux%20%7C%20macos-lightgrey)
[![License: MIT](https://img.shields.io/badge/license-MIT-yellow.svg)](LICENSE)

[Overview](#overview) • [Install](#install) • [Quick start](#quick-start) • [Plugins](#plugins) • [rpt-tui chains](#rpt-tui-chains) • [Settings](#settings) • [Development](#development)

</div>

## Overview

rpt keeps a penetration test report as a plain folder of Markdown findings and pages, and leaves everything beyond the format to plugins. This repo holds the plugins most reports need before they go out: checks that catch typos, messy Markdown, house-style slips and leaked secrets, a way to share a report with its secrets masked, screenshots from the clipboard, and a renderer.

- **Wrapped, not rewritten.** The checkers wrap proven tools ([rumdl](https://github.com/rvben/rumdl), [Harper](https://github.com/Automattic/harper), [Vale](https://vale.sh), [betterleaks](https://github.com/betterleaks/betterleaks)) and turn their output into rpt problems with file, line and column. The checking itself lives in the [themis](https://github.com/astr4liteEx/themis) tool, which also works on text that isn't in a report.
- **Offline.** Nothing touches the network except `rpt plugins-setup`, which downloads the pinned backends once and checks their sha256.
- **Changes go through rpt.** A plugin that changes a report does it with rpt's write commands and `--if-rev`, so it never breaks a file or overwrites an edit.
- **Fits rpt-tui.** The checkers fill [rpt-tui](https://github.com/astr4liteEx/rpt-tui)'s Problems panel on `c`, and six ready-made chains add checks, screenshots and exports to its palette.

## Install

You need [rpt](https://github.com/astr4liteEx/rpt) **v0.2.0** (report kind schema 3, report format 2; the plugins declare the exact kinds they depend on). A newer rpt that changes a required kind hides these plugins until a release here supports it.

**From a release:** download `rpt-plugins_<version>_<os>_<arch>.tar.gz` (`linux` or `darwin`, `amd64` or `arm64`), check it against `SHA256SUMS`, and put the `rpt-*` programs on your `PATH`:

```sh
sha256sum --check --ignore-missing SHA256SUMS
tar xzf rpt-plugins_v0.1.0_linux_amd64.tar.gz
install rpt-plugins_v0.1.0_linux_amd64/rpt-* ~/.local/bin/
```

**With [gah](https://github.com/get-gah/gah):** installs every plugin from the latest release to `~/.local/bin`:

```sh
gah install astr4liteEx/rpt-plugins --unattended
```

**From source** (Go 1.27): every plugin, into `$(go env GOPATH)/bin`:

```sh
go install github.com/astr4liteEx/rpt-plugins/plugins/...@latest
```

**From a clone** (Go 1.27): builds every plugin into `~/.local/bin`, or `$PREFIX/bin`, or a folder you pass. Name plugins after the folder to install only those:

```sh
scripts/install.sh
scripts/install.sh ~/bin lint spag
```

**Then fetch the backends and install the chains:**

```sh
rpt plugins-setup
```

This downloads rumdl, harper-cli, Vale and betterleaks at their pinned versions into `~/.local/share/themis/backends/`, checking each sha256, and writes the rpt-tui chains to `~/.config/rpt-tui/chains.d/rpt-plugins.yaml`. The plugins look for a backend in `$THEMIS_BACKENDS`, then that folder, then `PATH`. A checker whose backend is missing exits 3 and says to run this command.

> [!IMPORTANT]
> The plugins are developed and tested on Linux. The macOS builds are provided but not tested. Windows isn't supported.

## Quick start

On a report (the [`testdata/report`](testdata/report) fixture here has a problem planted for each checker):

```sh
cd my-report

rpt lint                 # Markdown problems, as warnings
rpt spag                 # spelling and grammar (en-GB by default)
rpt style                # wording and house style
rpt secrets              # anything that looks like a secret, as errors
rpt check                # rpt validate and every checker at once; exits 1 on any error

rpt screenshot F-003 --caption "Login bypass" --clipboard     # or a file instead of --clipboard

rpt assemble | rpt render-md --out ../share --client "Acme Ltd"
rpt assemble | rpt redact --hosts | rpt render-md --out ../share-redacted
```

`rpt check` is the gate before an export: run it in CI, or let the `export-report` chain run it for you. Each checker prints a table on a terminal and JSON Lines `problem` records in a pipe, and exits 0 for warnings only, 1 for any error and 3 when it couldn't check.

## Plugins

| Command | Role | What it does |
| --- | --- | --- |
| [`rpt lint`](plugins/rpt-lint) | checker | Lints findings and pages as Markdown with rumdl |
| [`rpt spag`](plugins/rpt-spag) | checker | Spelling and grammar with Harper, with a pentest word list and hostname-aware spelling |
| [`rpt style`](plugins/rpt-style) | checker | Wording and house style with Vale: sentence-case headings, product names, pentest terms; team styles optional |
| [`rpt secrets`](plugins/rpt-secrets) | checker | Secrets in findings, pages and text evidence with betterleaks, plus NTLM, Kerberos and Basic-auth rules |
| [`rpt check`](plugins/rpt-check) | | Runs `rpt validate` and every checker plugin, merges their problems, one exit code |
| [`rpt redact`](plugins/rpt-redact) | filter | Masks secrets, and optionally client names and hosts, in an assembled report and its text evidence |
| [`rpt screenshot`](plugins/rpt-screenshot) | sink | Adds an image from a file or the clipboard to a finding or page, captioned and linked |
| [`rpt render-md`](plugins/rpt-render-md) | renderer | Renders an assembled report as a portable, lint-clean `report.md` with its evidence |
| [`rpt plugins-setup`](plugins/rpt-plugins-setup) | | Downloads the pinned backends and installs the rpt-tui chains |

Each plugin's README covers its flags, settings, rule names and exit codes. Every plugin answers `--help` and `--describe`, and completes its arguments through rpt.

## rpt-tui chains

`rpt plugins-setup chains` installs six chains for rpt-tui's palette: `check-finding` and `check-page` (every checker on the selection), `add-screenshot` and `add-page-screenshot`, `export-report` (gated by `rpt check`) and `export-redacted`. See [chains/README.md](chains/README.md) for what each asks for and how to bind a key.

## Settings

Plugins keep their settings in the report's `rpt.yaml` under `x-<command>`, and for every report in `~/.config/rpt/plugins/<command>/config.yaml`:

```sh
rpt config set x-spag.dialect us
rpt config set x-lint.disable '[MD033]'
rpt config set x-check.checkers '[lint, secrets]'
```

`rpt validate` checks each `x-<command>` section against the plugin's schema, so a typo is an error. Raise or lower a rule's level with `rules:` in `rpt.yaml` (`rpt config set rules.spag/SpellCheck error`).

## Development

```sh
scripts/check.sh            # what CI runs: gofmt, vet, tests and the conformance harness
scripts/check.sh -update    # rewrite the golden files in testdata/expect; review the diff
scripts/release.sh --snapshot
```

`scripts/check.sh` builds the pinned rpt into `.cache/bin` and fetches the pinned backends into `.cache/data`. The conformance harness (`go run ./conformance`) builds every plugin, runs it in a sandbox against `testdata/report`, and holds it to rpt's plugin protocol, its `--describe`, its golden output and its exit codes, then runs every chain's steps. See [CONTRIBUTING.md](CONTRIBUTING.md).

Versions are pinned in one place each: rpt and this repo's own version in [`versions`](versions), the backends in the themis tool's `versions` file. The whole repo shares one version and one release.

## License

[MIT](LICENSE). The backends keep their own licences: rumdl, Vale and betterleaks are MIT, Harper is Apache-2.0.
