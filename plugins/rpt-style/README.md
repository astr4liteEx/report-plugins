# rpt-style

`rpt style` checks wording and house style in a report's findings and pages: pentest terms, product names, sentence-case headings, vague link text. A team can add its own rules. It checks the prose a reader sees: every section and heading, the title, image captions and link text. It is a checker: rpt-tui's `c` runs it and lists its problems in the Problems panel.

## Backend

rpt-style wraps [Vale](https://vale.sh) **3.27.0** (MIT licence), pinned in the [themis](https://github.com/astr4liteEx/themis) tool's `versions` file. The checking itself is themis' (`themis lint`, `spell`, `style`, `secrets`); this plugin reads the report through rpt and applies its `x-` settings. A house style needs rules a team writes and shares, and Vale is built for exactly that: its styles are folders of YAML rules, and many teams already have one. Harper (rpt-spag) and rumdl (rpt-lint) can't express such rules.

rpt-style writes Vale's whole config for each run, so a `.vale.ini` in the report, Vale's global config in `~/.config/vale`, and `VALE_*` variables never apply. Vale runs in a throwaway folder with a clean environment, and rpt-style never downloads styles (no `vale sync`). Vale takes about 10 ms per run.

## Install

```sh
rpt plugins-setup backends
```

This (or `themis setup`, which is the same) downloads Vale, checks its sha256 against the pin, and installs it in `~/.local/share/themis/backends/vale-3.27.0/`. rpt-style looks for it in `$THEMIS_BACKENDS`, then that folder, then `PATH`. A Vale from `PATH` whose version differs from the pin gives a warning on stderr.

## Usage

```text
rpt style [<id>...] [--all] [--strict]
```

- With no IDs, it checks every finding and page. With IDs (`F-001`, `P-002`), it checks only those.
- `--all` also shows rules at Vale's `suggestion` level, as warnings. Without it they're hidden.
- `--strict` makes warnings set exit code 1. They stay warnings.

On a terminal, problems print as a table. In a pipe they are JSON Lines `problem` records, with one line per problem on stderr.

rpt-tui's `c` runs `rpt style` with every other checker. The shipped `check-finding` and `check-page` chains run it on the selected finding or page.

## The shipped `rpt` style

On unless `styles` leaves it out. Every rule is a warning, and none checks spelling (rpt-spag does).

| Rule | Flags |
| --- | --- |
| `rpt.Headings` | headings not in sentence case (`## Proof of Concept`); acronyms and product names such as "Burp Suite" are allowed |
| `rpt.Title` | a title not in sentence case |
| `rpt.Terms` | "pen test", "pentest", "pentester" and the like: use "penetration test" |
| `rpt.SQLi` | "SQLi" in prose: use "SQL injection" |
| `rpt.Products` | "Github", "Javascript", "Powershell" and similar; domain names like `github.com` are left alone |
| `rpt.ClickHere` | "click here" |
| `rpt.Absolutes` | "very unique", "completely impossible" |

Improve it, or add names to the heading exceptions, by pull request.

## Team styles

A team style is an ordinary Vale style folder, so an existing one works as it is. Put it in `~/.config/rpt/plugins/style/styles/<Name>/` (share it by git or a zip), then pick it per report or for every report:

```sh
rpt config set x-style.styles '[rpt, Acme]'
```

The list replaces the default, so `[Acme]` alone turns the `rpt` style off. A style folder can't be named `rpt`: the shipped one always wins, and rpt-style says so. Vale's levels carry over: a team rule at `level: error` is an rpt error, which blocks an export gate.

## What it checks

| Checked | Skipped |
| --- | --- |
| every section, custom ones included, and headings | frontmatter other than `title` |
| the `title` | inline code and code blocks |
| image captions and link text | URLs and HTML comments |

## Settings

Settings live under `x-style` in the report's `rpt.yaml`, or in `~/.config/rpt/plugins/style/config.yaml` for every report. The report's value replaces the user's, key by key. `rpt validate` checks `x-style` against rpt-style's schema.

| Key | Type | Default | Flag | Meaning |
| --- | --- | --- | --- | --- |
| `styles` | list of style names | `[rpt]` | | The Vale styles to apply |
| `suggestions` | boolean | `false` | `--all` | Show suggestion-level rules |
| `disable` | list of rules | `[]` | | Rules to turn off, as `Style.Rule` (`rpt.Terms`) |
| `enable` | list of rules | `[]` | | Rules to turn on, including ones a style ships off |
| `strict` | boolean | `false` | `--strict` | Warnings make the exit code 1 |
| `ignore` | list of `{rule, finding, text?}` | `[]` | | Silence one rule in one finding or page, optionally only where the flagged text holds `text` |

```yaml
x-style:
  disable: [rpt.SQLi]
  ignore:
    - {rule: rpt.Headings, finding: F-002, text: Burp Repeater}
```

An `ignore` entry names no line, so it survives edits. One that matches nothing gives the warning `style/unusedIgnore`. Whenever something is silenced, stderr says so: `rpt-style: 1 problem ignored, 1 rule disabled by rpt.yaml`.

An unknown key in the user file gives a warning. A bad value, a style with no folder, or a rule in `disable` or `enable` that no style in use has stops the run with exit 3 naming the file and key.

## Problems

Rules are Vale's `Style.Rule`, prefixed `style/` (`style/rpt.Terms`, `style/Acme.Client`). Vale's `error` is an rpt error and `warning` a warning; `suggestion` shows as a warning with `--all`. To change a level for a report, use `rules:` in `rpt.yaml`:

```yaml
rules:
  style/rpt.Headings: error
```

Columns are bytes, as rpt counts them.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Done, with no errors (warnings don't count unless strict) |
| 1 | An error-level problem, or a warning with `--strict` or `strict: true` |
| 2 | Unknown flag |
| 3 | Couldn't run: no report, Vale missing or failing (a broken team rule, say), or an unusable setting |

A finding rpt can't read is skipped with a notice on stderr; `rpt validate` reports it.

## Limits

- It never fixes anything; the fix is in each message.
- Some checks overlap: Harper (rpt-spag) also flags "very unique" and product names like "Github", and rumdl (rpt-lint) also flags "click here" link text. Turn one off with `disable` if the doubles bother you.
- The write-good, proselint and alex styles aren't bundled. Install them as team styles to use them: download a release from [vale-cli/write-good](https://github.com/vale-cli/write-good) (MIT), [vale-cli/proselint](https://github.com/vale-cli/proselint) (BSD-3-Clause) or [vale-cli/alex](https://github.com/vale-cli/alex) (MIT) and unpack its style folder into `~/.config/rpt/plugins/style/styles/`.
- A match that runs across a line break is reported on its first line.
- Linux is tested. The darwin builds are provided but untested. Windows isn't supported.
