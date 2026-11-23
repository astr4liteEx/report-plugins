// Package problems is how a plugin reports: the themis tool's problem
// output (problem records on stdout and one line each on stderr, or a table
// on a terminal, and the exit code that follows), named rpt-<command>.
//
// Importing it also points a missing backend's message at
// `rpt plugins-setup backends`, which installs the same pinned backends as
// `themis setup`.
package problems

import (
	"io"

	"github.com/astr4liteEx/rpt/sdk"

	"github.com/astr4liteEx/themis/backend"
	cp "github.com/astr4liteEx/themis/problems"
)

func init() { backend.SetupCommand = "rpt plugins-setup backends" }

// The exit codes a checker uses (rpt's protocol).
const (
	ExitOK       = cp.ExitOK
	ExitProblems = cp.ExitProblems
	ExitUsage    = cp.ExitUsage
	ExitFailed   = cp.ExitFailed
)

// Out collects one run's problems; see the themis tool's problems.Out.
type Out = cp.Out

// Source gives a problem's source line for the terminal view.
type Source = cp.Source

// New starts the output for plugin command (as in rpt <command>): stderr
// lines start rpt-<command>, and problems carry command.
func New(command string, stdout, stderr io.Writer) *Out {
	return cp.New("rpt-"+command, command, stdout, stderr)
}

// Text is a problem as one stderr line of plugin command.
func Text(command string, p sdk.Problem) string { return cp.Text("rpt-"+command, p) }

// Where is path[:line[:column]].
func Where(p sdk.Problem) string { return cp.Where(p) }

// ByteColumn turns a 1-based code-point column into a byte column.
func ByteColumn(line string, col int) int { return cp.ByteColumn(line, col) }
