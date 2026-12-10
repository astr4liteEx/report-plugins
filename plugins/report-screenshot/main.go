// Command report-screenshot adds an image to a finding or page, from a file
// or the clipboard, captioned and linked: `report screenshot F-003 --caption
// "login bypass" shot.png` stores it as
// findings/evidence/F-003-01-login-bypass.png and appends
// ![login bypass](evidence/F-003-01-login-bypass.png) to the PoC.
//
// The write is report's: one `report evidence add --as … --link … --if-rev …`,
// so the file, the evidence list and the link change together or not at
// all. The plugin takes the image (a dragged path cleaned up, or the
// clipboard), checks it is an image of a sane size, and names it.
package main

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/astr4liteEx/report/sdk"

	reportplugins "github.com/astr4liteEx/report-plugins"
	"github.com/astr4liteEx/report-plugins/internal/problems"
	"github.com/astr4liteEx/report-plugins/internal/settings"
)

const command = "screenshot"

//go:embed describe.json
var describeJSON []byte

// config is x-screenshot.
type config struct {
	MaxSize string `json:"max_size,omitzero"`
	Section string `json:"section,omitzero"`
	Link    *bool  `json:"link,omitzero"`
}

func description() sdk.Description {
	var d sdk.Description
	if err := json.Unmarshal(describeJSON, &d); err != nil {
		panic(err)
	}
	d.Version = reportplugins.Pins().Repo
	return d
}

func main() {
	d := description()
	sdk.Main(sdk.Plugin{Description: d, Run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
		return run(context.Background(), d, args, stdin, stdout, stderr, system())
	}})
}

// flags are the command line.
type flags struct {
	owner, caption, file, section, maxSize string
	clipboard, noLink, dryRun              bool
	captionSet                             bool
}

func parse(args []string) (flags, error) {
	var f flags
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(a, "=")
		dest := map[string]*string{"--caption": &f.caption, "--section": &f.section, "--max-size": &f.maxSize}[name]
		switch {
		case dest != nil:
			if !hasVal {
				if i+1 >= len(args) {
					return f, fmt.Errorf("%s needs a value", name)
				}
				i++
				val = args[i]
			}
			*dest = val
			f.captionSet = f.captionSet || name == "--caption"
		case a == "--clipboard":
			f.clipboard = true
		case a == "--no-link":
			f.noLink = true
		case a == "--dry-run":
			f.dryRun = true
		case a == "--":
			pos = append(pos, args[i+1:]...)
			i = len(args)
		case strings.HasPrefix(a, "-") && a != "-":
			return f, fmt.Errorf("unknown flag %s", a)
		default:
			pos = append(pos, a)
		}
	}
	switch {
	case len(pos) == 0:
		return f, errors.New("name the finding or page: F-003 or P-001")
	case len(pos) > 2:
		return f, fmt.Errorf("one image at a time; got %d files", len(pos)-1)
	}
	f.owner = pos[0]
	if !ownerRE.MatchString(f.owner) {
		return f, fmt.Errorf("%q isn't a finding or page ID such as F-003 or P-001", f.owner)
	}
	if len(pos) == 2 {
		f.file = pos[1]
	}
	if f.file != "" && f.clipboard {
		return f, errors.New("give a file or --clipboard, not both")
	}
	if f.file == "" && !f.clipboard {
		return f, errors.New("give the image: a file, or --clipboard")
	}
	if f.captionSet && strings.TrimSpace(f.caption) == "" {
		return f, errors.New("--caption is empty")
	}
	return f, nil
}

var ownerRE = regexp.MustCompile(`^[FP]-[0-9]+$`)

// env is what the plugin needs from the system, so tests can fake it.
type env struct {
	goos     string
	getenv   func(string) string
	lookPath func(string) (string, error)
	wsl      bool // running under WSL
	terminal bool // stdin and stderr are a terminal, so a caption can be asked for
	run      func(ctx context.Context, out string, name string, args ...string) error
}

func run(ctx context.Context, d sdk.Description, args []string, stdin io.Reader, stdout, stderr io.Writer, e env) int {
	out := problems.New(command, stdout, stderr)
	f, err := parse(args)
	if err != nil {
		out.Notice("%v\nusage: %s", err, d.Usage)
		return problems.ExitUsage
	}
	cfg := config{MaxSize: "50MB", Section: "poc"}
	loaded, err := settings.Load(ctx, command, d.Schemas.Config, &cfg)
	if err != nil {
		return out.Fail("%v", err)
	}
	for _, w := range loaded.Warnings {
		out.Notice("%s", w)
	}
	limit, err := size(cfg.MaxSize)
	if err != nil {
		return out.Fail("%v", loaded.Bad(err.Error(), "max_size"))
	}
	if f.maxSize != "" {
		if limit, err = size(f.maxSize); err != nil {
			out.Notice("--max-size: %v", err)
			return problems.ExitUsage
		}
	}
	section := cmpOr(f.section, cfg.Section)
	link := !f.noLink && (cfg.Link == nil || *cfg.Link)
	page := strings.HasPrefix(f.owner, "P-")
	if page {
		section = "body" // a page links evidence in its body
	}

	if !f.captionSet {
		if !e.terminal {
			out.Notice("--caption is required: it's the image's alt text and file name\nusage: %s", d.Usage)
			return problems.ExitUsage
		}
		fmt.Fprint(stderr, "Caption: ")
		line, _ := bufio.NewReader(stdin).ReadString('\n')
		if f.caption = strings.TrimSpace(line); f.caption == "" {
			out.Notice("no caption given; nothing added")
			return problems.ExitUsage
		}
	}
	f.caption = strings.Join(strings.Fields(f.caption), " ")

	tmp, err := os.MkdirTemp("", "report-screenshot-")
	if err != nil {
		return out.Fail("%v", err)
	}
	defer os.RemoveAll(tmp)
	src := filepath.Join(tmp, "image")
	if f.clipboard {
		c, err := pickClipboard(e)
		if err != nil {
			return out.Fail("%v", err)
		}
		cctx, cancel := context.WithTimeout(ctx, clipboardTimeout)
		err = c.capture(cctx, e, src)
		cancel()
		if err != nil {
			return out.Fail("reading the clipboard with %s: %v", c.name, err)
		}
	} else {
		path := cleanPath(f.file, e.wsl)
		if err := copyFile(path, src, limit); err != nil {
			if errors.Is(err, errTooBig) {
				out.Notice("%s is over %s; raise --max-size to add it", path, human(limit))
				return problems.ExitUsage
			}
			return out.Fail("%v", err)
		}
	}
	st, err := os.Stat(src)
	if err != nil {
		return out.Fail("%v", err)
	}
	if st.Size() > limit {
		out.Notice("the image is over %s; raise --max-size to add it", human(limit))
		return problems.ExitUsage
	}
	ext, err := imageType(src)
	if err != nil {
		out.Notice("%v", err)
		return problems.ExitUsage
	}

	// Read the owner, name the file, write; on a stale rev or a taken
	// name, read again and retry.
	var res sdk.Result
	for attempt := 0; ; attempt++ {
		kind := "finding"
		if page {
			kind = "page"
		}
		got, err := sdk.Call(ctx, nil, kind, "get", f.owner)
		if err != nil {
			return out.Fail("%v", err)
		}
		if got.Code != 0 {
			return passOn(got, stdout, stderr)
		}
		rev, refs := owner(got)
		name := fmt.Sprintf("%s-%02d-%s%s", f.owner, nextNumber(f.owner, refs, attempt), slug(f.caption), ext)
		addArgs := []string{"evidence", "add", "--as", name, "--if-rev", rev}
		if link {
			addArgs = append(addArgs, "--link", section, "--text", f.caption)
		}
		if f.dryRun {
			addArgs = append(addArgs, "--dry-run")
		}
		addArgs = append(addArgs, f.owner, src)
		if res, err = sdk.Call(ctx, nil, addArgs...); err != nil {
			return out.Fail("%v", err)
		}
		if attempt < 3 && (res.Stale() || taken(res)) {
			continue
		}
		if res.Code != 0 {
			return passOn(res, stdout, stderr)
		}
		for _, r := range res.Records {
			stdout.Write(append(r.Raw, '\n'))
		}
		io.WriteString(stderr, res.Stderr)
		ref := "evidence/" + name
		verb := "added"
		if f.dryRun {
			verb = "would add"
		}
		if link {
			fmt.Fprintf(stderr, "report-screenshot: %s to %s %s: ![%s](%s)\n", verb, f.owner, section, f.caption, ref)
		} else {
			fmt.Fprintf(stderr, "report-screenshot: %s to %s, not linked: %s\n", verb, f.owner, ref)
		}
		return problems.ExitOK
	}
}

// passOn writes what report printed and exits as it did.
func passOn(res sdk.Result, stdout, stderr io.Writer) int {
	for _, r := range res.Records {
		stdout.Write(append(r.Raw, '\n'))
	}
	io.WriteString(stderr, res.Stderr)
	return res.Code
}

// owner is the finding's or page's rev and the evidence refs it has.
func owner(res sdk.Result) (string, []string) {
	var o struct {
		Rev      string      `json:"rev"`
		Evidence []string    `json:"evidence"`
		Assets   []sdk.Asset `json:"assets"`
	}
	for _, r := range res.Records {
		if r.Kind == "finding" || r.Kind == "page" {
			json.Unmarshal(r.Raw, &o)
		}
	}
	refs := slices.Clone(o.Evidence)
	for _, a := range o.Assets {
		refs = append(refs, a.Ref, a.Path)
	}
	return o.Rev, refs
}

// taken reports a refusal because the --as name is already a file.
func taken(res sdk.Result) bool {
	return slices.ContainsFunc(res.Problems(), func(p sdk.Problem) bool {
		return p.Rule == "write" && strings.HasSuffix(p.Message, "already exists")
	})
}

// nextNumber is one more than the highest NN in the owner's
// <owner>-NN-… files, plus skip for names found taken on disk.
func nextNumber(owner string, refs []string, skip int) int {
	re := regexp.MustCompile(`^` + regexp.QuoteMeta(owner) + `-([0-9]{2,})-`)
	high := 0
	for _, r := range refs {
		if m := re.FindStringSubmatch(filepath.Base(r)); m != nil {
			if n, _ := strconv.Atoi(m[1]); n > high {
				high = n
			}
		}
	}
	return high + 1 + skip
}

// slug is the caption for a file name: lower case, runs of anything but
// a-z and 0-9 as one -, at most 40 characters, or "screenshot".
func slug(caption string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(caption), "-"), "-")
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-")
	}
	if s == "" {
		return "screenshot"
	}
	return s
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// cleanPath undoes what dragging a file onto a terminal adds: quotes,
// file:// URIs, backslash escapes, and under WSL a Windows path.
func cleanPath(p string, wsl bool) string {
	p = strings.TrimSpace(p)
	if len(p) >= 2 && (p[0] == '\'' || p[0] == '"') && p[len(p)-1] == p[0] {
		p = p[1 : len(p)-1]
	}
	if strings.HasPrefix(p, "file://") {
		if u, err := url.Parse(p); err == nil {
			p = u.Path
		}
		return p
	}
	if wsl {
		if w, ok := fromWindows(p); ok {
			return w
		}
	}
	// A shell-escaped path: \  \( \' and the like.
	if strings.Contains(p, `\`) {
		var b strings.Builder
		for i := 0; i < len(p); i++ {
			if p[i] == '\\' && i+1 < len(p) {
				i++
			}
			b.WriteByte(p[i])
		}
		p = b.String()
	}
	return p
}

// fromWindows maps C:\dir\f.png to /mnt/c/dir/f.png, and
// \\wsl.localhost\<distro>\home\f.png (or \\wsl$\…) to /home/f.png.
func fromWindows(p string) (string, bool) {
	if len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') && isLetter(p[0]) {
		return "/mnt/" + strings.ToLower(p[:1]) + "/" + strings.ReplaceAll(p[3:], `\`, "/"), true
	}
	for _, prefix := range []string{`\\wsl.localhost\`, `\\wsl$\`} {
		if len(p) > len(prefix) && strings.EqualFold(p[:len(prefix)], prefix) {
			rest := p[len(prefix):]
			_, path, _ := strings.Cut(rest, `\`) // drop the distro
			return "/" + strings.ReplaceAll(path, `\`, "/"), true
		}
	}
	return "", false
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

var errTooBig = errors.New("too big")

// copyFile copies a regular file of at most limit bytes.
func copyFile(from, to string, limit int64) error {
	st, err := os.Stat(from)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("%s isn't a file", from)
	}
	if st.Size() > limit {
		return errTooBig
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	o, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(o, io.LimitReader(in, limit+1)); err != nil {
		o.Close()
		return err
	}
	return o.Close()
}

// imageType is the extension for an image, read from its first bytes:
// PNG, JPEG, GIF or WebP. Anything else is refused.
func imageType(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 12)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	switch {
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return ".png", nil
	case bytes.HasPrefix(head, []byte("\xff\xd8\xff")):
		return ".jpg", nil
	case bytes.HasPrefix(head, []byte("GIF87a")), bytes.HasPrefix(head, []byte("GIF89a")):
		return ".gif", nil
	case len(head) == 12 && bytes.HasPrefix(head, []byte("RIFF")) && string(head[8:]) == "WEBP":
		return ".webp", nil
	case n == 0:
		return "", errors.New("the image is empty")
	}
	return "", errors.New("not a PNG, JPEG, GIF or WebP image; add other files with report evidence add")
}

// size reads 50MB, 512KB, 2GB or a byte count.
func size(s string) (int64, error) {
	units := map[string]int64{"KB": 1 << 10, "MB": 1 << 20, "GB": 1 << 30, "": 1}
	m := regexp.MustCompile(`^([0-9]+)(KB|MB|GB)?$`).FindStringSubmatch(strings.ToUpper(strings.TrimSpace(s)))
	if m == nil {
		return 0, fmt.Errorf("%q isn't a size such as 50MB", s)
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%q isn't a size such as 50MB", s)
	}
	return n * units[m[2]], nil
}

func human(n int64) string {
	for _, u := range []struct {
		s string
		n int64
	}{{"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}} {
		if n >= u.n && n%u.n == 0 {
			return fmt.Sprintf("%d%s", n/u.n, u.s)
		}
	}
	return fmt.Sprintf("%d bytes", n)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
