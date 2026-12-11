# report-spag

`report spag` checks spelling and grammar in a report's findings and pages, and reports each mistake as a warning. It checks the prose a reader sees: every section and heading, the title, and image captions. It is a checker: report-tui's `c` runs it and lists its problems in the Problems panel.

## Backend

report-spag wraps [Harper](https://github.com/Automattic/harper)'s `harper-cli` **3.3.0** (Apache-2.0 licence), pinned in the [prosecheck](https://github.com/astr4liteEx/prosecheck) tool's `versions` file. The checking itself is prosecheck' (`prosecheck lint`, `spell`, `style`, `secrets`); this plugin reads the report through report and applies its `x-` settings. Harper gives offline spelling and grammar with Markdown awareness, which can't reasonably be rebuilt, so report-spag wraps it. Nothing leaves the machine.

report-spag always passes Harper its own word list, so your editor's harper-ls dictionary never applies. Harper runs in a throwaway folder with a clean environment. All files go to Harper in one call, since each call costs about 0.8 s to start.

## Install

```sh
report plugins-setup backends
```

This (or `prosecheck setup`, which is the same) downloads `harper-cli`, checks its sha256 against the pin, and installs it in `~/.local/share/prosecheck/backends/harper-cli-3.3.0/`. report-spag looks for it in `$PROSECHECK_BACKENDS`, then that folder, then `PATH`. A `harper-cli` from `PATH` whose version differs from the pin gives a `spag/backendVersion` warning problem naming its path and version; `--strict` fails on it.

## Usage

```text
report spag [<id>...] [--dialect gb|us|au|ca|in] [--word <w>]... [--words <file>]... [--strict]
```

- With no IDs, it checks every finding and page. With IDs (`F-001`, `P-002`), it checks only those.
- `--dialect` picks the English to check against. The default is `gb`, which accepts both -ise and -ize.
- `--word <w>` accepts one more word for this run; repeat it for more. `--words <file>` reads one word per line.
- `--strict` makes warnings set exit code 1. They stay warnings.

On a terminal, problems print as a table. In a pipe they are JSON Lines `problem` records, with one line per problem on stderr. Each record carries Harper's replacements as `suggestions`.

report-tui's `c` runs `report spag` with every other checker. The shipped `check-finding` and `check-page` chains run it on the selected finding or page.

## What it checks

| Checked | Skipped |
| --- | --- |
| every section, custom ones included, and headings | frontmatter other than `title` (scope, severity, evidence paths, cvss) |
| the `title` | inline code and code blocks (raw tool output) |
| image captions (`![caption](path)`) and link text | link URLs and HTML comments |

Harper skips the title and captions inside a Markdown file, so report-spag hands them to Harper separately and maps each mistake back to its line and column.

## Words

Pentest reports are full of words a dictionary doesn't know. Three lists are accepted, together:

1. **The shipped pentest list** ([`words.txt`](words.txt)): tool names, vulnerability classes, protocols, standards and the like. It is always on. Add to it by pull request.
2. **`words` in the settings**, from `report.yaml` or the user file.
3. **The flags**, `--word` and `--words`, for one run.

Each entry is one exact token. A lowercase entry matches any case (`nmap` accepts `Nmap` and `NMAP`). A capitalised entry matches only itself. There are no patterns and no plural forms: list `webhooks` as well as `webhook`.

Hostnames, IP addresses and URLs need no entry: a spelling mistake inside a dotted name (`acme-web01.acme.local`) or a URL is dropped. A bare host name without dots (`acme-app03`) is still checked, so list its parts.

## Settings

Settings live under `x-spag` in the report's `report.yaml`, or in `~/.config/report/plugins/spag/config.yaml` for every report. The report's value replaces the user's, key by key, so a report's `words` replaces the user's `words` (the shipped list stays on). `report validate` checks `x-spag` against report-spag's schema.

| Key | Type | Default | Flag | Meaning |
| --- | --- | --- | --- | --- |
| `dialect` | `gb`, `us`, `au`, `ca` or `in` | `gb` | `--dialect` | The English to check against |
| `words` | list of words | `[]` | `--word`, `--words` (they add) | Extra accepted words |
| `disable` | list of rules | `[]` | | Harper rules to turn off (`SpellCheck`) |
| `enable` | list of rules | `[]` | | Rules to turn back on, including ones that ship off |
| `strict` | boolean | `false` | `--strict` | Warnings make the exit code 1 |
| `ignore` | list of `{rule, finding, text?}` | `[]` | | Silence one rule in one finding or page, optionally only where the flagged text holds `text` |

```sh
report config set x-spag.dialect us
report config set x-spag.words '[acme, web01]'
```

```yaml
x-spag:
  ignore:
    - {rule: SpellCheck, finding: F-003, text: Kerberoast}
```

An `ignore` entry names no line, so it survives edits. One that matches nothing gives the warning `spag/unusedIgnore`. Whenever something is silenced, stderr says so: `report-spag: 2 problems ignored by report.yaml`.

An unknown key in the user file gives a warning. A bad value, or a rule in `disable` that Harper doesn't have, stops the run with exit 3 naming the file and key.

## Problems

Rules are Harper's, prefixed `spag/` (`spag/SpellCheck`, `spag/AnA`, `spag/ModalOf`). Every problem is a **warning**. To raise or lower one for a report, use `rules:` in `report.yaml`:

```yaml
rules:
  spag/SpellCheck: error
```

Two rules ship off: `UseTitleCase` (report's headings are sentence case on purpose) and `SentenceCapitalization` (the dots in hostnames and lowercase tool names read as sentence ends). `enable` turns them back on. Columns are bytes, as report counts them. A token-shaped word (12 or more characters with letters and digits: a key, hash or base64) isn't checked, so a message never echoes a secret; report-secrets reports those.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Done, with no errors (warnings don't count unless strict) |
| 1 | An error-level problem, or a warning with `--strict` or `strict: true` |
| 2 | Unknown flag, or a bad `--dialect` |
| 3 | Couldn't run: no report, Harper missing or failing, an unreadable `--words` file, or an unusable setting |

A finding report can't read is skipped with a notice on stderr; `report validate` reports it.

## Limits

- report-spag is a safety net, not a proofreader. Harper misses some subject-verb agreement errors (`before it fetch`, `the developers has fixed`).
- It never fixes anything. Harper's suggestions are in each problem's `suggestions`.
- Harper's rules overlap a little with report-style: both flag "very unique", and Harper's `OrthographicConsistency` flags product names like "Github" as report-style's `report.Products` does. Turn one off with `disable` if the doubles bother you.
- Linux is tested. The darwin builds are provided but untested. Windows isn't supported.
