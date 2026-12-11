# report-check

`report check` runs `report validate` and the expected checker plugins on a report at once, and merges what they print into one result with one exit code. By default the expected set is the four stock checkers, so a missing or incompatible one stops the gate instead of quietly shrinking it. It is the gate the export chains use, and the command for CI:

```sh
report check            # the whole report
report check F-006      # one finding, through every checker
report check --strict   # warnings fail too
```

It finds no problems of its own about the report, so it declares no role. report-tui's `c` runs the checkers itself, and doesn't run `report check` as well.

## Which checkers

`report validate` always runs; it can't be skipped. Then the gate runs the expected checker set. The default is the complete stock gate: `lint`, `spag`, `style` and `secrets`, all required.

- `x-check.checkers: [lint, secrets]` in `report.yaml` replaces the expected set for the report. Every name must be installed and compatible: a missing name is `check/checkerMissing`, and an installed one this report can't run is `check/checkerIncompatible`, both errors. `x-check.checkers: []` means "whatever compatible checkers are installed".
- `--only lint,secrets` replaces the expected set for this run, and `--skip style` leaves a checker out. A name in `--only` or `--skip` that report doesn't know as a checker is a usage error. Skipping an expected checker weakens the gate, deliberately and visibly.

Community checkers on `PATH` are included when they are in the expected set, or when an empty set asks for everything installed. report-tui's `c` runs every checker itself and is narrowed by report-tui's own `config.yaml`.

### Independent reads, not a snapshot

`report check` is not a snapshot. `report validate` and every checker read the report separately, in parallel, with no shared transaction and no report-wide revision to compare. A report edited during the run can therefore produce a mixed-state verdict. Run the gate on a quiet report, or rerun it after edits. The problems themselves carry each file's `rev`; that detects a stale file after the fact, not a mixed gate.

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
| `check/checkerMissing` | error | The expected set names a checker that isn't installed, or isn't a checker. |
| `check/checkerIncompatible` | error | The expected set names a checker whose declared record versions this report can't satisfy, or one a built-in command shadows. |
| `check/noProblems` | warning | A checker exited 1 but printed no problem records, so its verdict is unknown. `--strict` fails on it. |
| `check/badOutput` | warning | A checker printed lines that aren't records. They're left out, and the message counts them. |

## Settings

```yaml
x-check:
  checkers: [lint, spag, style, secrets]   # the default; [] means whatever is installed
  strict: false
  timeout: 5m
```

## Exit codes

The worst result wins.

| Code | Meaning |
| --- | --- |
| 0 | No errors (warnings don't count unless strict) |
| 1 | An error problem from any command (including a missing or incompatible expected checker), or a warning under strict |
| 2 | Usage error (a bad flag, an unknown checker in `--only` or `--skip`) |
| 3 | A checker couldn't check, or report-check couldn't run (no report, report failing) |

A checker that fails doesn't stop the others: their problems are all reported, and the run then exits 3.
