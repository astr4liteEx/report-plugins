// Command rpt-plugins-setup installs what the stock plugins need besides
// themselves: `rpt plugins-setup backends` downloads each pinned backend,
// checks its sha256 against the checks tool's versions file, and puts it in
// checks' backends folder (the same as `checks setup`); `rpt plugins-setup chains` installs the rpt-tui
// chains. With no argument it does both. It touches the network only here.
package main

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"slices"
	"time"

	"github.com/astr4liteEx/rpt/sdk"

	"github.com/astr4liteEx/checks"
	"github.com/astr4liteEx/checks/backend"

	rptplugins "github.com/astr4liteEx/rpt-plugins"
	"github.com/astr4liteEx/rpt-plugins/internal/problems"
)

const command = "plugins-setup"

//go:embed describe.json
var describeJSON []byte

func description() sdk.Description {
	var d sdk.Description
	if err := json.Unmarshal(describeJSON, &d); err != nil {
		panic(err)
	}
	d.Version = rptplugins.Pins().Repo
	return d
}

func main() {
	d := description()
	client := &http.Client{Timeout: 5 * time.Minute}
	sdk.Main(sdk.Plugin{Description: d, Run: func(args []string, _ io.Reader, stdout, stderr io.Writer) int {
		return run(context.Background(), d, client, checks.Pins(), args, stdout, stderr)
	}})
}

func run(ctx context.Context, d sdk.Description, client *http.Client, pins checks.Versions, args []string, stdout, stderr io.Writer) int {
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
		fmt.Fprintf(stdout, "chains: rpt-plugins %s ships none yet\n", rptplugins.Pins().Repo)
	}
	return problems.ExitOK
}

// backends installs every pinned backend for this OS and arch, in name order.
func backends(ctx context.Context, out *problems.Out, client *http.Client, pins checks.Versions, stdout io.Writer) int {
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
			return out.Fail("no %s %s build for %s; rpt-plugins supports linux and darwin on amd64 and arm64", name, pin.Version, platform)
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
