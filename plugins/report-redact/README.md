# report-redact

`report redact` masks the secrets in an assembled report, and on request the client's name and the hosts tested, so a report that holds real credentials on purpose can be shared. It is a filter: it sits between `report assemble` and a renderer, and never touches the report's own files.

```sh
report assemble | report redact --out ./redacted --hosts --terms client.txt | report render-md --out ./share
```

A report going to its client normally passes the `report secrets` gate instead. report-redact is for the other case, such as a report shared with another team, an example for training, or a write-up: the redacted-export chain runs it in place of the gate.

## Backend

report-redact finds secrets with [betterleaks](https://github.com/betterleaks/betterleaks) **1.10.1** (MIT licence) and the same rules as report-secrets, NTLM, NetNTLM, Kerberos and Basic-auth rules included. Both are the [prosecheck](https://github.com/astr4liteEx/prosecheck) tool's (`prosecheck redact` masks a plain text the same way); this plugin handles the report record and its evidence and applies `x-redact`. It runs offline, in a throwaway folder with a scrubbed environment.

## Install

```sh
report plugins-setup backends
```

This (or `prosecheck setup`) installs betterleaks in `~/.local/share/prosecheck/backends/betterleaks-1.10.1/`. report-redact looks for it in `$PROSECHECK_BACKENDS`, then that folder, then `PATH`. A betterleaks from `PATH` whose version differs from the pin gives a `redact/backendVersion` warning problem naming its path and version in the output stream, so a downstream consumer can see what masked the report.

## Usage

```text
report redact [--out <dir>] [--terms <file>] [--hosts] [--drop-images] [--dry-run] < report.jsonl
```

- `--out <dir>` is where masked copies of text evidence go, at their report paths. Without it, a new temporary folder, named on stderr. It is never inside the report: report-redact refuses (exit 2). Changed files are written and synced in a temporary folder beside `--out` first and only then moved into place; a failed run leaves the folder as it was, and files the run didn't change stay.
- `--terms <file>` adds words to replace, one per line (`#` starts a comment), to those `x-redact.terms` sets. Each becomes `[CLIENT]`.
- `--hosts` renames the scope's hosts and IPs, wherever they appear: `ip-1`, `host-1`, `net-1` for a range. A host name covers its subdomains, and any IP inside a scope range is renamed too. The same host has the same name everywhere in the report.
- `--drop-images` leaves the images out: their assets, evidence entries and image links.
- `--dry-run` prints what would change as `problem` records (`redact/<rule>`, `redact/term`, `redact/host`) and no report.

## What it masks

- **Secrets, always.** Every string in each `report` record is scanned: titles, sections, page bodies, scope rows and any `x-` key. So is each text evidence file it links. Only the secret is replaced, by `[REDACTED:<rule>]`, which is the same for every copy of it. For a secret that was base64 or URL encoded, the whole encoded text is replaced. Values in report-secrets' allow list are masked too: accepting a test key for a client report doesn't make it shareable.
- **Terms, on request**, matched as whole words in any case: `Acme` matches `ACME` and the `acme` in `acme-web01`, but not `Acmeville`. A term with a label (`{term: web01, label: SERVER}`) becomes the label.
- **Hosts, with `--hosts`.**

File paths are never changed, so a client name in a folder name can't break an evidence link. They aren't shared either: a renderer copies the files and writes its own links.

```text
Authorization: Basic YWRtaW46UzNjcjN0UGFzcw==   →   Authorization: Basic [REDACTED:http-basic-auth]
postgres://admin:Pr0dPassw0rd!@db.acme.local    →   postgres://admin:[REDACTED:generic-credential-uri]@db.[CLIENT].local
curl https://10.0.0.5/login                     →   curl https://ip-1/login
```

## Evidence

- **Text evidence** with something to mask is copied, masked, into `--out` at its report path (`findings/evidence/F-006-capture.txt`), and the record's asset and the section links point at the copy. Unchanged files keep their paths.
- **Images, and other files that aren't text**, can't be read. They pass through unchanged, counted on stderr, or are left out with `--drop-images`. Blurring parts of an image is out of scope.
- **A text file over 10 MiB** stops the run (exit 3): passing it on unmasked could leak what the run is for. Mask it by hand, or remove it from the report.

## Settings

`x-redact` in `report.yaml`, or the user config `~/.config/report/plugins/redact/config.yaml`, read merged:

```yaml
x-redact:
  terms:
    - Acme
    - {term: web01, label: SERVER}
  hosts: true
  drop_images: false
```

## Output

stdout is the masked `report` record, then every other record as it came, problems and assemble's warnings included, so a renderer downstream still stops on an error problem from assemble. The record's members come out in sorted order. stderr gets one summary line:

```text
report-redact: masked 6 secrets (3 in evidence), 5 terms, 12 hosts; 4 files not checked, passed on (images and other files report-redact can't read); masked evidence in ./redacted
```

`--dry-run` prints problems instead, with the secret only as a masked preview. A problem about record text names the finding or page and the field (`sections.poc`); one about evidence gives its line and column.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Done (masking is success) |
| 1 | A stdin line wasn't a record: reported as an `input` problem and dropped |
| 2 | Usage error, or `--out` inside the report |
| 3 | Couldn't redact: betterleaks missing or failing, an unusable setting, evidence too large |

## Limits

- An IP outside the scope stays as it is with `--hosts`, even next to scope hosts. Add it to the scope, or as a term.
- Hosts are renamed only when they are written as a whole name or address. A host spelt another way (an IP as a decimal number, a name in a URL-encoded string) stays.
- It masks what betterleaks' rules find. A password typed in prose with nothing around it to recognise ("the password is summer2024") isn't found. Read the dry run before sharing.
