# rpt-lint

`rpt lint` lints a report's findings and pages as Markdown and reports each lint problem as a warning, so messy hand edits show up before the report goes out. It is a checker: rpt-tui's `c` runs it and lists its problems in the Problems panel.

## Backend

rpt-lint wraps [rumdl](https://github.com/rvben/rumdl) **0.3.5** (MIT licence), pinned in the [themis](https://github.com/astr4liteEx/themis) tool's `versions` file. The checking itself is themis' (`themis lint`, `spell`, `style`, `secrets`); this plugin reads the report through rpt and applies its `x-` settings. rumdl checks about 70 rules in a few milliseconds and writes stable JSON, so wrapping it beats writing a linter. rumdl is the only backend: a second one would bring a second config format and different rule behaviour.

rpt-lint always gives rumdl its own config, so a `.rumdl.toml` in the report or above it never applies. rumdl runs in a throwaway folder with a clean environment, keeps no cache, and runs no code-block tools.

## Install

```sh
rpt plugins-setup backends
```

This (or `themis setup`, which is the same) downloads rumdl, checks its sha256 against the pin, and installs it in `~/.local/share/themis/backends/rumdl-0.3.5/`. rpt-lint looks for rumdl in `$THEMIS_BACKENDS`, then that folder, then `PATH`. A rumdl from `PATH` whose version differs from the pin gives a warning on stderr.

## Usage

```text
rpt lint [<id>...] [--diff] [--strict]
```

- With no IDs, it lints every finding and page. With IDs (`F-001`, `P-002`), it lints only those.
- `--diff` prints the fixes rumdl would make as one unified diff (paths `a/findings/…`, `b/findings/…`) and changes nothing. Review it, then apply it in an editor or with `patch -p1` from the report root. Not every problem has a fix.
- `--strict` makes warnings set exit code 1. They stay warnings.

On a terminal, problems print as a table. In a pipe they are JSON Lines `problem` records, with one line per problem on stderr.

rpt-tui's `c` runs `rpt lint` with every other checker. The shipped `check-finding` and `check-page` chains run it on the selected finding or page.

## Settings

Settings live under `x-lint` in the report's `rpt.yaml`, or in `~/.config/rpt/plugins/lint/config.yaml` for every report. The report's value replaces the user's, key by key. `rpt validate` checks `x-lint` against rpt-lint's schema.

| Key | Type | Default | Flag | Meaning |
| --- | --- | --- | --- | --- |
| `disable` | list of rules | `[]` | | Rules to turn off (`MD033`) |
| `enable` | list of rules | `[]` | | Rules to turn back on, including ones that ship off |
| `strict` | boolean | `false` | `--strict` | Warnings make the exit code 1 |
| `ignore` | list of `{rule, finding, text?}` | `[]` | | Silence one rule in one finding or page, optionally only on lines holding `text` |
| `options` | map of rule to options | `{}` | | rumdl's per-rule options, e.g. `MD007: {indent: 4}` |

```sh
rpt config set x-lint.disable '[MD033]'
rpt config set x-lint.options.MD007.indent 4
```

```yaml
x-lint:
  ignore:
    - {rule: MD034, finding: F-003, text: "http://10.0.0.5"}
```

An `ignore` entry names no line, so it survives edits. One that matches nothing gives the warning `lint/unusedIgnore`. Whenever something is silenced, stderr says so: `rpt-lint: 2 problems ignored, 1 rule disabled by rpt.yaml`.

An unknown key in the user file gives a warning. A bad value, or a rumdl option that doesn't exist, stops the run with exit 3 naming the file and key.

## Problems

Rules are rumdl's, prefixed `lint/` (`lint/MD009`). Every lint problem is a **warning**, including ones rumdl calls errors. To raise or lower one for a report, use `rules:` in `rpt.yaml`:

```yaml
rules:
  lint/MD033: error   # inline HTML could run in an HTML report
```

These rules ship off: MD013 (line length), MD014 (`$` before commands without output), MD036 (bold step labels like `**Request**`), MD040 (fences without a language; raw pastes have none), MD041 and MD043 (they clash with rpt's frontmatter and fixed headings). Every other rumdl default is on. Columns are bytes, as rpt counts them.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Done, with no errors (warnings don't count unless strict) |
| 1 | An error-level problem, or a warning with `--strict` or `strict: true` |
| 2 | Unknown flag |
| 3 | Couldn't run: no report, rumdl missing or failing, or an unusable setting |

A finding rpt can't read is skipped with a notice on stderr; `rpt validate` reports it.

## Limits

- `--diff` shows every fix rumdl has for the rules that are on, including problems an `ignore` entry silences.
- MD059 (link text like "click here") overlaps rpt-style's `rpt.ClickHere`.
- Fixes that change the frontmatter or headings can't go through rpt's commands, so rpt-lint never applies fixes itself.
- Linux is tested. The darwin builds are provided but untested. Windows isn't supported.
