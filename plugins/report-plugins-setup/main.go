// Command report-plugins-setup installs what the stock plugins need besides
// themselves: `report plugins-setup backends` downloads each pinned backend,
// checks its sha256 against the prosecheck tool's versions file, and puts it in
// prosecheck' backends folder (the same as `prosecheck setup`); `report plugins-setup
// chains` installs the report-tui chains in report-tui's chains.d. With no argument it does both. It touches the network only here.
package main

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/astr4liteEx/report/sdk"

	"github.com/astr4liteEx/prosecheck"
	"github.com/astr4liteEx/prosecheck/backend"

	reportplugins "github.com/astr4liteEx/report-plugins"
	"github.com/astr4liteEx/report-plugins/internal/problems"
)

const command = "plugins-setup"

//go:embed describe.json
var describeJSON []byte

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
	client := &http.Client{Timeout: 5 * time.Minute}
	sdk.Main(sdk.Plugin{Description: d, Run: func(args []string, _ io.Reader, stdout, stderr io.Writer) int {
		return run(context.Background(), d, client, prosecheck.Pins(), args, stdout, stderr)
	}})
}

func run(ctx context.Context, d sdk.Description, client *http.Client, pins prosecheck.Versions, args []string, stdout, stderr io.Writer) int {
	out := problems.New(command, stdout, stderr)
	what := ""
	switch {
	case len(args) == 0:
	case len(args) == 1 && (args[0] == "backends" || args[0] == "chains"):
		what = args[0]
	default:
		out.Notice("unknown argument %q\nusage: %s", args[0], d.Usage)
		return problems.ExitUsage
	}
	if what == "" || what == "backends" {
		if code := backends(ctx, out, client, pins, stdout); code != problems.ExitOK {
			return code
		}
	}
	if what == "" || what == "chains" {
		path, err := installChains(reportplugins.Pins().Repo, reportplugins.Chains)
		if err != nil {
			return out.Fail("%v", err)
		}
		fmt.Fprintf(stdout, "chains: installed at %s\n", path)
		if why := verifyChains(ctx, path); why != "" {
			out.Notice("chains: installed, but report-tui won't read the pack: %s", why)
		}
	}
	return problems.ExitOK
}

// chainsPath is report-tui's chains.d file for report-plugins:
// $XDG_CONFIG_HOME/report-tui/chains.d/report-plugins.yaml, else under ~/.config.
func chainsPath() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("no XDG_CONFIG_HOME or home folder to install the chains in")
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "report-tui", "chains.d", "report-plugins.yaml"), nil
}

// installChains rewrites the chains.d file whole, through a temporary file
// so report-tui never reads half of it. It never touches config.yaml.
func installChains(version string, chains []byte) (string, error) {
	path, err := chainsPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	header := fmt.Sprintf("# Managed by report-plugins %s (report plugins-setup chains). Don't edit: override\n# a chain with one of the same name in report-tui's config.yaml.\n", version)
	tmp, err := os.CreateTemp(filepath.Dir(path), ".report-plugins-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append([]byte(header), chains...)); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	return path, nil
}

// verifyChains asks report-tui, when it is installed, to read the installed
// pack the way it will at startup. Exit 1 is the documented "pack not usable";
// exit 2 means an older report-tui without --check-chain-pack, which is left to
// its startup reader. The file stays installed: a newer report-tui may read it,
// and a warning is more useful than deleting the user's pack.
func verifyChains(ctx context.Context, path string) string {
	bin, err := exec.LookPath("report-tui")
	if err != nil {
		return ""
	}
	out, err := exec.CommandContext(ctx, bin, "--check-chain-pack", path).CombinedOutput()
	if err == nil {
		return ""
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 1 {
		return ""
	}
	why := strings.TrimSpace(string(out))
	if why == "" {
		why = "the pack isn't usable"
	}
	return why
}

// backends installs every pinned backend for this OS and arch, in name order.
func backends(ctx context.Context, out *problems.Out, client *http.Client, pins prosecheck.Versions, stdout io.Writer) int {
	platform := runtime.GOOS + "/" + runtime.GOARCH
	names := slices.Sorted(func(yield func(string) bool) {
		for n := range pins.Backends {
			if !yield(n) {
				return
			}
		}
	})
	for _, name := range names {
		pin := pins.Backends[name]
		a, ok := pin.Assets[platform]
		if !ok {
			return out.Fail("no %s %s build for %s; report-plugins supports linux and darwin on amd64 and arm64", name, pin.Version, platform)
		}
		path, fresh, err := backend.Install(ctx, client, name, pin.Version, a)
		if err != nil {
			return out.Fail("%v", err)
		}
		state := "already installed"
		if fresh {
			state = "installed"
		}
		fmt.Fprintf(stdout, "%s %s: %s at %s\n", name, pin.Version, state, path)
	}
	return problems.ExitOK
}
