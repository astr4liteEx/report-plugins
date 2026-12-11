// Package reportplugins holds what every plugin and the harness share from the
// repo root: the pins in the versions file. The backends' pins are the
// checks tool's (prosecheck.Pins).
package reportplugins

import (
	_ "embed"
	"fmt"

	"go.yaml.in/yaml/v3"
)

//go:embed versions
var versionsFile []byte

// BuildVersion is stamped by the shared release script. A snapshot archive
// reports "snapshot"; a source/checkout build keeps the versions file's pin.
var BuildVersion = ""

// Versions is the versions file: every pinned version in the repo.
type Versions struct {
	// Repo is this repo's release, as every plugin's --describe reports it.
	Repo string `yaml:"report-plugins"`
	// Report is the report release CI tests against.
	Report string `yaml:"report"`
}

// Pins parses the embedded versions file. It panics on a broken file, which
// the repo's own tests catch before any release.
func Pins() Versions {
	v, err := ParseVersions(versionsFile)
	if err != nil {
		panic(err)
	}
	if BuildVersion != "" {
		v.Repo = BuildVersion
	}
	return v
}

// ParseVersions parses a versions file.
func ParseVersions(b []byte) (Versions, error) {
	var v Versions
	if err := yaml.Unmarshal(b, &v); err != nil {
		return v, fmt.Errorf("versions: %w", err)
	}
	if v.Repo == "" || v.Report == "" {
		return v, fmt.Errorf("versions: report-plugins and report are required")
	}
	return v, nil
}
