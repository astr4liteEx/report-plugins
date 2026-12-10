# report-check

`report check` runs `report validate` and every checker plugin on a report at once, and merges what they print into one result with one exit code. It is the gate the export chains use, and the command for CI:

```sh
report check            # the whole report
report check F-006      # one finding, through every checker
report check --strict   # warnings fail too
```

It finds no problems of its own about the report, so it declares no role. report-tui's `c` runs the checkers itself, and doesn't run `report check` as well.

## Which checkers

`report validate` always runs; it can't be skipped. Then every plugin `report help --json` lists with the `checker` role, except shadowed ones and those that don't fit this report (`incompatible`). Community checkers on `PATH` are included, as in report-tui. To narrow the set:

- `x-check.checkers: [lint, secrets]` in `report.yaml`, for the report. A name there that isn't installed is an error problem (`check/checkerMissing`), so a gate never passes quietly without it.
- `--only lint,secrets` and `--skip style`, for the run. A name that isn't a checker is a usage error.

## Usage

```text
report check [<id>...] [--only <a,b>] [--skip <a,b>] [--strict] [--timeout <duration>]
```

- Finding and page IDs (`F-001`, `P-002`) are passed to `report validate` and to every checker.
- `--strict` (or `x-check.strict`) makes a warning fail the run. It applies to the merged result and is never passed on: a community checker without `--strict` would exit 2.
- `--timeout` (or `x-check.timeout`) is how long each checker may run, such as `90s` or `10m`. The default is `5m`.

The checkers run in parallel, at most one per CPU.

## Output

- **stdout:** each command's records as it printed them, `report validate`'s first and then the checkers' by name, so the output is the same from run to run. A problem keeps its `command` (`validate`, `lint`, …). report-check's own problems come last.
- **stderr:** each command's stderr as it wrote it, in the same order. Nothing is parsed.
- **On a terminal**, the problems show together the way report shows them, sorted by place, with their source lines and totals. Each command's stderr still comes through, less the lines its problems became, so nothing shows twice. A secret report-secrets found is masked in any line shown.

report-check's own problems:

| Rule | Level | When |
| --- | --- | --- |
| `check/checkerFailed` | error | A checker couldn't check: it exited 2 or 3, couldn't start, or ran past the timeout. The message names it and gives its first stderr line. |
| `check/checkerMissing` | error | `x-check.checkers` names a checker that isn't installed. |
| `check/badOutput` | warning | A checker printed lines that aren't records. They're left out, and the message counts them. |

## Settings

```yaml
x-check:
  checkers: [lint, spag, style, secrets]
  strict: false
  timeout: 5m
```

## Exit codes

The worst result wins.

| Code | Meaning |
| --- | --- |
| 0 | No errors (warnings don't count unless strict) |
| 1 | An error problem from any command, or a warning under strict |
| 2 | Usage error (a bad flag, an unknown checker in `--only` or `--skip`) |
| 3 | A checker couldn't check, or report-check couldn't run (no report, report failing) |

A checker that fails doesn't stop the others: their problems are all reported, and the run then exits 3.
