package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// Tree is a folder's files: path (slash-separated) to content.
type Tree map[string][]byte

func snapshot(dir string) (Tree, error) {
	t := Tree{}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return t, nil
	}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		t[filepath.ToSlash(rel)] = b
		return nil
	})
	return t, err
}

// Diff says how after differs from t, for people and golden files: "+ path"
// for a new file, "- path" for a gone one, "~ path" for a changed one, each
// text file followed by its lines (new files whole; changed files as the
// lines removed and added).
func (t Tree) Diff(after Tree) string {
	var paths []string
	for p := range t {
		paths = append(paths, p)
	}
	for p := range after {
		if _, ok := t[p]; !ok {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	var b strings.Builder
	for _, p := range paths {
		old, had := t[p]
		cur, has := after[p]
		switch {
		case had && !has:
			fmt.Fprintf(&b, "- %s\n", p)
		case !had && has:
			fmt.Fprintf(&b, "+ %s%s\n", p, describe(cur))
			if text(cur) {
				for l := range strings.Lines(string(cur)) {
					fmt.Fprintf(&b, "  + %s", ensureNL(l))
				}
			}
		case !bytes.Equal(old, cur):
			fmt.Fprintf(&b, "~ %s%s\n", p, describe(cur))
			if text(old) && text(cur) {
				lineDiff(&b, string(old), string(cur))
			}
		}
	}
	return b.String()
}

func describe(b []byte) string {
	if text(b) {
		return ""
	}
	return fmt.Sprintf(" (%d bytes, sha256 %x)", len(b), sha256.Sum256(b))
}

func text(b []byte) bool {
	return utf8.Valid(b) && !bytes.ContainsRune(b, 0)
}

func ensureNL(s string) string {
	if strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

// lineDiff writes the lines only in old ("-") and only in cur ("+"), after
// trimming the common head and tail: enough to review a small change.
func lineDiff(b *strings.Builder, old, cur string) {
	a, c := strings.SplitAfter(old, "\n"), strings.SplitAfter(cur, "\n")
	i := 0
	for i < len(a) && i < len(c) && a[i] == c[i] {
		i++
	}
	j := 0
	for j < len(a)-i && j < len(c)-i && a[len(a)-1-j] == c[len(c)-1-j] {
		j++
	}
	fmt.Fprintf(b, "  @ line %d\n", i+1)
	for _, l := range a[i : len(a)-j] {
		if l != "" {
			fmt.Fprintf(b, "  - %s", ensureNL(l))
		}
	}
	for _, l := range c[i : len(c)-j] {
		if l != "" {
			fmt.Fprintf(b, "  + %s", ensureNL(l))
		}
	}
}
