package main

import (
	"fmt"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Spec is a plugin's plugins/report-<command>/conformance.yaml: what to run
// against the fixture and which golden file each run is held to. The roles
// come from --describe, never from here.
type Spec struct {
	// Backends are the executables the plugin wraps. The missing-backend
	// check hides them and expects exit 3 with one line naming one.
	Backends []string `yaml:"backends"`
	// Runs are the plugin's runs against a fresh copy of testdata/report,
	// each held to its golden file, testdata/expect/<name>.txt.
	Runs []Run `yaml:"runs"`
	// BadSetting is an x-<command> section with an unusable value, which
	// must make the plugin exit 3. Checkers default to {strict: maybe}.
	BadSetting map[string]any `yaml:"bad_setting"`
	// UserConfig is planted as the user's config.yaml in the hostile run;
	// the fixture's x-<command> section must override it, so the output
	// stays the same.
	UserConfig map[string]any `yaml:"user_config"`
}

// Run is one invocation of the plugin.
type Run struct {
	Name string   `yaml:"name"`
	Args []string `yaml:"args"`
	// Stdin is "" (none), "assemble" (report assemble's report record), or a
	// path relative to testdata/.
	Stdin string `yaml:"stdin"`
	// Env adds NAME=value entries.
	Env []string `yaml:"env"`
	// Output is "records" (the default: every stdout line is a record) or
	// "text", for a mode that prints something else, such as report lint
	// --diff. A text run's stdout is held to the golden file unsorted.
	Output string `yaml:"output"`
}

func loadSpec(path string) (Spec, error) {
	var s Spec
	b, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&s); err != nil {
		return s, fmt.Errorf("%s: %w", path, err)
	}
	seen := map[string]bool{}
	for _, r := range s.Runs {
		if r.Name == "" {
			return s, fmt.Errorf("%s: a run has no name", path)
		}
		if seen[r.Name] {
			return s, fmt.Errorf("%s: two runs named %s", path, r.Name)
		}
		seen[r.Name] = true
		if r.Output != "" && r.Output != "records" && r.Output != "text" {
			return s, fmt.Errorf("%s: run %s: output is records or text, not %q", path, r.Name, r.Output)
		}
	}
	return s, nil
}
