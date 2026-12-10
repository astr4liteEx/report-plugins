# report-screenshot

`report screenshot` adds an image to a finding or page, from a file or the clipboard, with a caption, and links it where it belongs:

```sh
report screenshot F-003 --caption "Login bypass" ~/Pictures/shot.png
report screenshot F-003 --caption "Admin panel" --clipboard
report screenshot P-001 --caption "Attack path" diagram.png
```

The first stores `findings/evidence/F-003-01-login-bypass.png`, lists it in F-003's `evidence`, and appends `![Login bypass](evidence/F-003-01-login-bypass.png)` to the PoC. It is a writer: the write is one `report evidence add`, so the file, the list and the link change together or not at all.

For other files (tool output, pcaps), use `report evidence add` directly. To remove, recaption or reorder images, use report's own commands: `report evidence remove`, `report evidence set … caption`, or move the link in the text.

## Usage

```text
report screenshot <id> --caption <text> [<file> | --clipboard] [--section <key>] [--no-link] [--max-size <n>] [--dry-run]
```

- `<id>` is a finding (`F-003`) or a page (`P-001`). On a page, the image goes in `pages/evidence/` and is linked in its body.
- `--caption` is required. It becomes the alt text and the slug in the file name. On a terminal without it, report-screenshot asks for one.
- `<file>` is the image to add. A path dragged onto the terminal works as it is pasted: surrounding quotes, `file://` URIs and `\ ` escapes are undone, and under WSL a Windows path (`C:\Users\…`, `\\wsl.localhost\<distro>\…`) is mapped to its Linux path.
- `--clipboard` reads the image from the clipboard instead, with a 20 second timeout.
- `--section` is the finding section to link into: a key or a heading (default `poc`).
- `--no-link` only lists the file and doesn't link it.
- `--max-size` is the largest image accepted, such as `20MB` (default `50MB`).
- `--dry-run` checks everything, prints what it would add, and writes nothing.

## The image

The type is read from the file's first bytes, not its name: PNG, JPEG, GIF and WebP are accepted, and anything else is refused. The stored file is named `<id>-<NN>-<slug>.<ext>`:

- NN is one more than the highest number among the owner's files of that form, so gaps left by removals aren't reused. A name already on disk is skipped.
- The slug is the caption in lower case, with each run of anything but `a-z` and `0-9` turned into `-`. It is at most 40 characters, or `screenshot` if nothing is left.

## Clipboard

| System | Tool |
| --- | --- |
| macOS | `osascript` (built in) |
| Linux, Wayland | `wl-paste` (wl-clipboard) |
| Linux, X | `xclip` |
| WSL | `powershell.exe`, Windows' clipboard |

On Linux the first that fits wins: Wayland when `WAYLAND_DISPLAY` is set and `wl-paste` is installed, then X, then WSL. With none, report-screenshot names what to install. You can always save the image and give its path instead.

## Settings

```yaml
x-screenshot:
  max_size: 50MB
  section: poc
  link: true      # false is --no-link
```

## Output

stdout is the record `report evidence add` prints: the finding or page as written. stderr gets the link line, `report-screenshot: added to F-003 poc: ![Login bypass](evidence/F-003-01-login-bypass.png)`.

If the finding changes between reading it and writing (report-tui saved it, say), report refuses the write. report-screenshot then reads the finding again and retries, a few times at most.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Added |
| 1 | report refused the write, such as no such finding; its problem is on stdout |
| 2 | Usage error: no caption or image, not an image, over the size limit |
| 3 | Couldn't read the file or the clipboard, or an unusable setting |
