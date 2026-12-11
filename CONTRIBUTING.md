# Contributing

The plugins follow report's plugin contract: read [the plugin protocol](https://github.com/astr4liteEx/report/blob/main/docs/plugin-protocol.md) and [the plugin guide](https://github.com/astr4liteEx/report/blob/main/docs/plugin-guide.md) first, and use the terms in [report's glossary](https://github.com/astr4liteEx/report/blob/main/GLOSSARY.md) (finding, page, problem, evidence, section). This file adds the rules this repo holds its plugins to.

## Checking your change

```sh
scripts/check.sh            # gofmt, vet, tests and the conformance harness: what CI runs
scripts/check.sh -update    # rewrite the golden files, then review the diff
go run ./conformance lint   # the harness on one plugin
```

A plugin is done when the harness passes. Give each plugin a `plugins/report-<command>/conformance.yaml` listing its runs (`name`, `args` with `$OUT`/`$REPORT`/`$TESTDATA`, `stdin`, `env`, `output: text` for a mode that doesn't print records), a `bad_setting` and any `user_config` to plant. Golden output goes to `testdata/expect/<run>.txt`. The harness runs every plugin in a sandbox (a throwaway `HOME`, `XDG_*` and cache) and again with hostile backend settings planted, and expects the same output. `conformance/testdata/plugins/report-fakecheck/` is the smallest complete checker; `plugins/report-lint` is the best real template.

The fixture is `testdata/report`. Its planted problems are listed in [testdata/README.md](testdata/README.md); add one finding per checker when a plugin needs more, and list it there.

## House rules

**Wrap first, weighed.** When an open-source tool already does the job well, wrap it and turn its output into report records. Weigh that against writing your own (fit, install size, maintenance, offline use) and say why in the plugin's README.

**Offline by default.** No plugin uses the network. Backends are never bundled or downloaded by a plugin: `report plugins-setup` is the one place that downloads, pinned and checked by sha256.

**Read and change the report through report.** Change a report only with report's write commands (`finding`, `page`, `scope`, `evidence`, `config` with `add`/`set`/`unset`/`remove`) through `$REPORT_BIN`, falling back to `report`. Pass `--if-rev` whenever the change was computed from something you read. Learn about the report from report's commands (`finding get` and `page get --json --lines`, `config get`, `evidence get`), never by parsing `report.yaml`, `scope.csv` or frontmatter yourself. A checker may load a finding file report names, read-only, to hand it to its backend.

**The checking lives in prosecheck.** The backend calls, shipped rule sets, word list and position mapping belong to the [prosecheck](https://github.com/astr4liteEx/prosecheck) tool, so they work on text outside a report too. A checker plugin is a thin adapter: read the items through report, call prosecheck, prefix the rules with the command, then apply levels, filters and settings. A change to what a check finds goes into prosecheck.

**Isolate the backend.** Always pass the backend its config, word list or rules explicitly, and never let it read settings from the report, `HOME`, `XDG_*` or the environment (`.rumdl.toml`, `.gitleaksignore`, `~/.config/vale/.vale.ini` and the like).

### Checkers

- **Items.** Check the finding and page files `finding get --json --lines` and `page get --json --lines` list, or those whose IDs (`F-001`, `P-001`) are given. Use report's `lines` to place a backend's line in a section or the frontmatter. Skip a file report reports as unreadable, with a notice; `report validate` reports it.
- **Prose checkers check what a reader sees:** body prose, link text, the `title` and evidence captions. They skip all code and every other frontmatter key, and they only report, never rewrite.
- **Rule names** are `<command>/<backend rule>` (`lint/MD025`) or `<command>/<camelCase>` for the plugin's own.
- **Levels.** Warnings by default for lint, spag and style; errors for secrets. Apply `rules:` from `report config get` to your own rules.
- **Problems** set `command` and the `rev` of their file, and `path` relative to the report root. They go to stdout as records and to stderr as lines; on a terminal a table replaces the records. Add `column` and `end_column` (1-based bytes) when the backend gives a span.
- **Exit codes:** 1 if any problem is an error, 0 for warnings only or none, 2 for a usage error, and **3 when the check couldn't run** (backend missing, crashed or timed out; no report), with one stderr line saying why. Never exit 0 or 1 for a check that didn't run, or it looks clean.
- **report-tui** runs every checker on `c` as `report <name>` with no arguments and stops it after 5 minutes: check the whole report and finish well within that.

### Settings

A report keeps a plugin's settings in `report.yaml` under `x-<command>`; the user layer is `$XDG_CONFIG_HOME/report/plugins/<command>/config.yaml`. Read them merged with `report config get --merged x-<command>`. Maps merge; a later list or value replaces the earlier one; shipped lists (word list, default rules) are always on, and flags add to lists. Declare a strict `schemas.config` in `--describe` (`additionalProperties: false`), so `report validate` reports typos. At run time, warn on an unknown key and exit 3 on an unusable value. A lasting choice gets a setting with the same meaning as its flag.

### `--describe`, Go and layout

- Write plugins in Go with report's `sdk` module and `sdk.Main`, which answers `--describe`, `--help` and completion. Use the shared packages in `internal/` (`reportcli`, `problems`, `settings`, `checker`) rather than repeating them.
- Each plugin's `--describe` is `plugins/report-<command>/describe.json`, embedded, with `version` filled from the `versions` file. It declares `roles` and per-kind `requires.schema_versions` (for example `{"finding": {"min": 3, "max": 3}}`) plus `requires.format`; the closed maxima are on purpose. It depends only on the binary, since report caches it.
- Build for Linux, amd64 and arm64.
- Each plugin lives in `plugins/report-<command>/` with its code, tests and a README: what it does, its backend and why, install, usage, settings, problems, exit codes and limits.
- The whole repo is one version: a change to any plugin, chain or pin bumps it in `versions`.

### Chains

The report-tui chains are in `chains/report-plugins.yaml`, with no hotkeys. A chain name must differ from every report command and plugin and from report-tui's built-in chains and palette actions. A chain about one item comes as a finding version and a page version. Each chain has runs in `chains/conformance.yaml` (`env`, optional `name` and `setup` lines, `exit`, `golden`), and the harness runs its steps on the fixture, so a flag change that breaks a chain fails CI.

## Releasing

1. Bump `report-plugins:` in `versions` and commit.
2. Before tagging, try it in report-tui: run `report plugins-setup`, open `testdata/report`, press `c` (the four checkers report into Problems and `e` jumps to a line), and run each chain once.
3. Tag with an annotated tag whose body is the release notes, and push it. The release workflow runs `scripts/release.sh` and attaches the archives and `SHA256SUMS`.
