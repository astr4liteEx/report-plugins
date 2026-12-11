# report-render-md

`report render-md` turns an assembled report into a portable Markdown folder: `report.md` and an `evidence/` folder holding the files it shows. Read it as it is, put it in a wiki, or turn it into PDF or DOCX with pandoc.

```sh
report assemble | report render-md --out ./share --client "Acme Ltd" --period "1-5 May 2026"
report assemble | report redact --out ./masked | report render-md --out ./share
pandoc share/report.md --resource-path share -o report.pdf
```

It is a renderer: it reads the `report` record `report assemble` prints, writes only `--out`, never changes the report, and prints no document on stdout, only the problem records it passes on. The export chains use it by default.

## Usage

```text
report render-md --out <dir> [--title <t>] [--client <c>] [--period <p>] [--author <a>] [--force] < report.jsonl
```

- `--out <dir>` is required. It is never inside the report (exit 2). A folder that already holds files is refused unless `--force`, which replaces the `report.md` and `evidence/` a previous run wrote and leaves anything else alone. The new export is written and synced in a temporary folder beside `--out` first; `--force` replaces the old export only when the new one is complete, so a failed run leaves the previous export intact.
- `--title` is the document title (default "Penetration test report"). `--client`, `--period` and `--author` add an engagement line, each only if given. `x-render-md.author` sets a default author, usually in the user config.

## Layout

The layout is fixed:

1. `# <title>` and the engagement line.
2. `## Summary`: a table of finding counts per severity, in the report's severity order, then a table of the findings (ID, title, severity, targets).
3. The pages and the findings, in the report's `order`. A page is `## <title>` with its body, its headings pushed down one level. Each finding is `## <ID> <title>`, in severity order then by ID, with a severity and targets line, then one `###` per section in the report's heading order, its headings pushed down two levels. A section the report doesn't list comes after the others, headed by its key.
4. `### Evidence` under a finding or page, for files its text doesn't already show: an image is shown, any other file linked.

Targets read `host:port/protocol`, from the target or its scope row. `x-` keys are never printed.

The result is lint clean: report-lint's rules report nothing about the layout. A problem in the report's own text, such as a "click here" link, still shows, since the text is printed as written. Trailing spaces are tidied: two or more stay a line break (as two), fewer are dropped.

## Evidence

Every file a finding or page lists or links is copied to `evidence/` under its own name. If another file already has that name, `-2`, `-3` and so on are added. Links in the text point at the copies. A missing file is skipped with a line on stderr. After `report redact`, the masked copies are the ones used.

## Output

Nothing on stdout. stderr gets one line, `report-render-md: wrote share/report.md: 6 findings, 1 page, 5 evidence files`, plus any missing files.

If the input holds an error-level problem, the report is broken. report-render-md then passes that problem on to stdout, writes nothing and exits 1. Warning problems, before or after the report record, are passed on unchanged and not rendered: `report assemble` appends them for what it left out. A write that fails leaves `--out` as it was.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Written |
| 1 | An error problem in the input (nothing written), or a line that isn't a record |
| 2 | Usage error: no `--out`, `--out` inside the report or not empty, not exactly one report record |
| 3 | Couldn't write, or an unusable setting |
