# report-tui chains

`report-plugins.yaml` holds ready-made [report-tui](https://github.com/astr4liteEx/report-tui) chains for the stock plugins. Install them with:

```sh
report plugins-setup chains
```

This writes `~/.config/report-tui/chains.d/report-plugins.yaml` (under `$XDG_CONFIG_HOME` when set), replacing the whole file. It never touches your `config.yaml`. `report plugins-setup` with no argument installs the backends too. report-tui reads the file at start-up and on `reload-config`.

The pack declares `format: 1` and `requires.report_tui: ">=0.3.0 <1.0.0"`. A report-tui outside that range drops the whole file with a toast rather than loading half of it. When `report-tui` is on `PATH`, `plugins-setup chains` runs `report-tui --check-chain-pack` on the installed file and warns on stderr if it would be dropped; it leaves the file for a newer report-tui.

## The chains

| Chain | Needs | What it does |
| --- | --- | --- |
| `check-finding` | a finding | `report lint`, `spag`, `style` and `secrets` on the selected finding. Each step runs even if the one before it fails, so you see every result |
| `check-page` | a page | The same, on the selected page |
| `add-screenshot` | a finding | Asks for `CAPTION` and an optional `FILE`, then `report screenshot`: adds the image from the file, or from the clipboard when `FILE` is empty, and links it in the PoC |
| `add-page-screenshot` | a page | The same, linked in the page body |
| `export-report` | | The gate `report check` (validate plus every checker), then `report assemble` piped to `RENDER` |
| `export-redacted` | | `report validate`, then `report assemble \| report redact \| RENDER`. `HOSTS` renames hosts and IPs; `TERMS` is a file of words to replace. It has no secrets gate: masking the secrets replaces it |

Both exports ask for `OUT`, a folder **outside** the report (`~/share/acme`, `../share`; a path relative to the report folder would land inside it, which report-render-md refuses). `RENDER` is the command the assembled report is piped to. It defaults to `report render-md --force --out "$OUT"`, and is kept between runs, so edit it once to add `--client "Acme Ltd"` or use another renderer. `--force` replaces only the `report.md` and `evidence/` a previous export wrote.

## The gate

`export-report` stops at `report check` when anything is an error: a broken report, a detected secret, an error you set with `rules:` in `report.yaml`, or a missing or incompatible expected checker. The expected set defaults to the four stock checkers, so the gate cannot shrink silently; set `x-check.checkers` to require another set, or `x-check.checkers: []` to run whatever compatible checkers are installed. Warnings show but don't stop it. To make warnings fail it too, set `strict` for the checker, as in `report config set x-spag.strict true`.

`report check` is a set of independent reads, not a snapshot: `report validate` and every checker read the report separately, in parallel. A report edited during the gate can produce a mixed verdict; run it on a quiet report, and rerun after edits.

`x-check.checkers` narrows only `report check` and the gate. report-tui's `c` runs every checker itself and is narrowed by `checkers:` in report-tui's own `config.yaml`.

A gate holds only on the path that runs it. `report assemble | report render-md` typed by hand skips it, and report doesn't enforce plugins. In CI, run `report check` before rendering. For a hand pipeline, `report assemble --check | report render-md` refuses an error-level report: assemble prints no report record, so the renderer writes nothing and exits 1.

## Changing a chain or binding a key

The shipped chains have no hotkeys. To bind one, or to change a chain, define a chain of the same name in report-tui's `config.yaml`. It takes precedence over the shipped one, and `report plugins-setup chains` never overwrites it:

```yaml
chains:
  check-finding:
    key: ctrl-k
    needs: finding
    steps:
      - { run: 'report lint "$REPORT_FINDING_ID"', allow_failure: true }
      - { run: 'report spag "$REPORT_FINDING_ID"', allow_failure: true }
```

The chain replaces the shipped one whole, so copy its steps.

## Tests

`conformance.yaml` lists runs for each chain. `go run ./conformance` checks the file against what report-tui reads (names, keys, `needs`, parameters, no hotkeys, no clash with report's commands or report-tui's built-ins, only installed commands), then runs each chain's steps as report-tui would on a copy of `testdata/report` and compares the result with `testdata/expect/chain-<name>.txt`.
