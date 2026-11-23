// Package problems is how a checker reports: problem records on stdout and
// text on stderr (rpt ADR 0011), or one table when stdout is a terminal, and
// the exit code that follows from them.
package problems

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"unicode/utf8"

	"github.com/astr4liteEx/rpt/sdk"
)

// The exit codes a checker uses (rpt's protocol).
const (
	ExitOK       = 0 // no errors (warnings alone don't fail, unless strict)
	ExitProblems = 1 // an error-level problem, or a warning under --strict
	ExitUsage    = 2 // a usage error, and only that
	ExitFailed   = 3 // the check couldn't run; the output says nothing about the report
)

// Out collects one run's problems and writes them as they come: each as a
// record on stdout and a line on stderr. When stdout is a terminal it writes
// only a table, at Flush.
type Out struct {
	command        string
	stdout, stderr io.Writer
	table          bool
	// Strict makes a warning fail the run too (--strict, strict: true). The
	// problems keep their levels.
	Strict bool

	seen   []sdk.Problem
	errors bool
	warns  bool
	err    error
}

// New starts the output for plugin command (as in rpt <command>). A table
// replaces the records when stdout is a terminal.
func New(command string, stdout, stderr io.Writer) *Out {
	return &Out{command: command, stdout: stdout, stderr: stderr, table: IsTerminal(stdout)}
}

// IsTerminal reports whether w is a terminal (a character device).
func IsTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// Add reports a problem this plugin found: it sets Kind and Command.
func (o *Out) Add(p sdk.Problem) {
	p.Kind = sdk.KindProblem
	p.Command = o.command
	o.emit(p)
}

// Pass reports a problem another command found (rpt's exists, say),
// unchanged: a problem's command is never changed downstream.
func (o *Out) Pass(p sdk.Problem) {
	p.Kind = sdk.KindProblem
	o.emit(p)
}

func (o *Out) emit(p sdk.Problem) {
	switch p.Level {
	case sdk.Error:
		o.errors = true
	default:
		o.warns = true
	}
	if o.table {
		o.seen = append(o.seen, p)
		return
	}
	if err := sdk.Emit(o.stdout, p); err != nil && o.err == nil {
		o.err = err
	}
	fmt.Fprintln(o.stderr, Text(o.command, p))
}

// Notice writes one line for people on stderr, prefixed rpt-<command>.
func (o *Out) Notice(format string, args ...any) {
	fmt.Fprintf(o.stderr, "rpt-%s: %s\n", o.command, fmt.Sprintf(format, args...))
}

// Fail writes why the check couldn't run and returns ExitFailed, for
// `return out.Fail(...)`.
func (o *Out) Fail(format string, args ...any) int {
	o.Notice(format, args...)
	return ExitFailed
}

// Flush writes the table, when stdout is a terminal, and returns the exit
// code: ExitProblems for an error (or a warning under Strict), else ExitOK.
// A failed write to stdout is ExitFailed.
func (o *Out) Flush() int {
	if o.table && len(o.seen) > 0 {
		o.writeTable()
	}
	if o.err != nil {
		fmt.Fprintf(o.stderr, "rpt-%s: writing output: %v\n", o.command, o.err)
		return ExitFailed
	}
	if o.errors || (o.Strict && o.warns) {
		return ExitProblems
	}
	return ExitOK
}

// Table reports whether the output is a table for people.
func (o *Out) Table() bool { return o.table }

func (o *Out) writeTable() {
	slices.SortStableFunc(o.seen, Compare)
	tw := tabwriter.NewWriter(o.stdout, 0, 0, 2, ' ', 0)
	for _, p := range o.seen {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", Where(p), p.Level, p.Rule, p.Message)
	}
	tw.Flush()
}

// Compare orders problems by path, line, column and rule.
func Compare(a, b sdk.Problem) int {
	return cmp.Or(
		cmp.Compare(a.Path, b.Path),
		cmp.Compare(a.Line, b.Line),
		cmp.Compare(a.Column, b.Column),
		cmp.Compare(a.Rule, b.Rule),
		cmp.Compare(a.Message, b.Message),
	)
}

// Where is path[:line[:column]].
func Where(p sdk.Problem) string {
	var b strings.Builder
	b.WriteString(p.Path)
	if p.Line > 0 {
		fmt.Fprintf(&b, ":%d", p.Line)
		if p.Column > 0 {
			fmt.Fprintf(&b, ":%d", p.Column)
		}
	}
	return b.String()
}

// Text is a problem as one stderr line, in the protocol's form:
// rpt-<command>: <path>:<line>:<column>: [warning: ]<message> [<rule>].
func Text(command string, p sdk.Problem) string {
	level := ""
	if p.Level != sdk.Error {
		level = "warning: "
	}
	return fmt.Sprintf("rpt-%s: %s: %s%s [%s]", command, Where(p), level, p.Message, p.Rule)
}

// ByteColumn turns a 1-based column counted in code points, as most
// backends give it, into the 1-based byte column rpt uses. A column past the
// end of the line maps past its last byte.
func ByteColumn(line string, col int) int {
	if col <= 1 {
		return col
	}
	b, n := 0, 1
	for b < len(line) && n < col {
		_, size := utf8.DecodeRuneInString(line[b:])
		b += size
		n++
	}
	return b + 1 + (col - n)
}

// UTF16Column turns a 1-based column counted in UTF-16 code units (some
// JavaScript and LSP tools) into a 1-based byte column.
func UTF16Column(line string, col int) int {
	if col <= 1 {
		return col
	}
	b, n := 0, 1
	for b < len(line) && n < col {
		r, size := utf8.DecodeRuneInString(line[b:])
		b += size
		n++
		if r >= 0x10000 {
			n++
		}
	}
	return b + 1 + (col - n)
}
