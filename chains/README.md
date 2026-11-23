# rpt-tui chains

`rpt-plugins.yaml` holds ready-made [rpt-tui](https://github.com/astr4liteEx/rpt-tui) chains for the stock plugins. Install them with:

```sh
rpt plugins-setup chains
```

This writes `~/.config/rpt-tui/chains.d/rpt-plugins.yaml` (under `$XDG_CONFIG_HOME` when set), replacing the whole file. It never touches your `config.yaml`. `rpt plugins-setup` with no argument installs the backends too. rpt-tui reads the file at start-up and on `reload-config`.

## The chains

| Chain | Needs | What it does |
| --- | --- | --- |
| `check-finding` | a finding | `rpt lint`, `spag`, `style` and `secrets` on the selected finding. Each step runs even if the one before it fails, so you see every result |
| `check-page` | a page | The same, on the selected page |
| `add-screenshot` | a finding | Asks for `CAPTION` and an optional `FILE`, then `rpt screenshot`: adds the image from the file, or from the clipboard when `FILE` is empty, and links it in the PoC |
| `add-page-screenshot` | a page | The same, linked in the page body |
| `export-report` | | The gate `rpt check` (validate plus every checker), then `rpt assemble` piped to `RENDER` |
| `export-redacted` | | `rpt validate`, then `rpt assemble \| rpt redact \| RENDER`. `HOSTS` renames hosts and IPs; `TERMS` is a file of words to replace. It has no secrets gate: masking the secrets replaces it |

Both exports ask for `OUT`, a folder **outside** the report (`~/share/acme`, `../share`; a path relative to the report folder would land inside it, which rpt-render-md refuses). `RENDER` is the command the assembled report is piped to. It defaults to `rpt render-md --force --out "$OUT"`, and is kept between runs, so edit it once to add `--client "Acme Ltd"` or use another renderer. `--force` replaces only the `report.md` and `evidence/` a previous export wrote.

## The gate

`export-report` stops at `rpt check` when anything is an error: a broken report, a detected secret, or an error you set with `rules:` in `rpt.yaml`. Warnings show but don't stop it. To make warnings fail it too, set `strict` for the checker, as in `rpt config set x-spag.strict true`. To leave a checker out of the gate, list the ones it should run in `x-check.checkers`.

`x-check.checkers` narrows only `rpt check` and the gate. rpt-tui's `c` runs every checker itself and is narrowed by `checkers:` in rpt-tui's own `config.yaml`.

A gate holds only on the path that runs it. `rpt assemble | rpt render-md` typed by hand skips it, and rpt doesn't enforce plugins. In CI, run `rpt check` before rendering.

## Changing a chain or binding a key

The shipped chains have no hotkeys. To bind one, or to change a chain, define a chain of the same name in rpt-tui's `config.yaml`. It takes precedence over the shipped one, and `rpt plugins-setup chains` never overwrites it:

```yaml
chains:
  check-finding:
    key: ctrl-k
    needs: finding
    steps:
      - { run: 'rpt lint "$RPT_FINDING_ID"', allow_failure: true }
      - { run: 'rpt spag "$RPT_FINDING_ID"', allow_failure: true }
```

The chain replaces the shipped one whole, so copy its steps.

## Tests

`conformance.yaml` lists runs for each chain. `go run ./conformance` checks the file against what rpt-tui reads (names, keys, `needs`, parameters, no hotkeys, no clash with rpt's commands or rpt-tui's built-ins, only installed commands), then runs each chain's steps as rpt-tui would on a copy of `testdata/report` and compares the result with `testdata/expect/chain-<name>.txt`.
