// Command report-fakebad breaks the rules a checker keeps, one each, so the
// harness's tests can see every check fail. Never copy it.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/astr4liteEx/report/sdk"
)

func main() {
	sdk.Main(sdk.Plugin{
		Description: sdk.Description{
			Summary: "Breaks every rule",
			Usage:   "fakebad [<id>...]", // doesn't start "report fakebad"
			Version: "v9.9.9",            // not the repo's version
			Roles:   []string{"checker"},
			// A requirement no host can meet, and a range without a max.
			Requires: &sdk.Requires{SchemaVersions: map[string]sdk.Range{"finding": {Min: 4}}},
			// no schemas
		},
		Run: run,
	})
}

func run(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	for _, a := range args {
		if a == "--strict" {
			continue // ignored: warnings never fail
		}
		if strings.HasPrefix(a, "-") {
			return 1 // a usage error must be 2
		}
	}
	wd, _ := os.Getwd()
	if os.Getenv("BETTERLEAKS_CONFIG") != "" {
		return 0 // picks up settings from the environment
	}
	enc := json.NewEncoder(stdout) // records even on a terminal
	// An absolute path, a rule without the command's prefix, no rev, an
	// error, no stderr line, and exit 0 anyway.
	enc.Encode(map[string]any{"kind": "problem", "path": wd + "/pages/P-001-executive-summary.md", "line": 6, "rule": "typo", "level": "error", "message": "absolute", "command": "fakebad"})
	enc.Encode(map[string]any{"kind": "problem", "path": "pages/P-001-executive-summary.md", "line": 999, "rule": "fakebad/far", "level": "warning", "message": "past the end", "command": "fakebad"})
	os.WriteFile("fakebad.cache", []byte("x"), 0o644) // changes the report
	fmt.Fprintln(stderr, "report-fakebad: done")
	return 0
}
