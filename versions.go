// Package rptplugins holds what every plugin and the harness share from the
// repo root: the pins in the versions file. The backends' pins are the
// checks tool's (checks.Pins).
package rptplugins

import (
	_ "embed"
	"fmt"

	"go.yaml.in/yaml/v3"
)

//go:embed versions
var versionsFile []byte

// Versions is the versions file: every pinned version in the repo.
type Versions struct {
	// Repo is this repo's release, as every plugin's --describe reports it.
	Repo string `yaml:"rpt-plugins"`
	// Rpt is the rpt release CI tests against.
	Rpt string `yaml:"rpt"`
}

// Pins parses the embedded versions file. It panics on a broken file, which
// the repo's own tests catch before any release.
func Pins() Versions {
	v, err := ParseVersions(versionsFile)
	if err != nil {
		panic(err)
	}
	return v
}

// ParseVersions parses a versions file.
func ParseVersions(b []byte) (Versions, error) {
	var v Versions
	if err := yaml.Unmarshal(b, &v); err != nil {
		return v, fmt.Errorf("versions: %w", err)
	}
	if v.Repo == "" || v.Rpt == "" {
		return v, fmt.Errorf("versions: rpt-plugins and rpt are required")
	}
	return v, nil
}
