// Package settings reads a plugin's settings, the x-<command> section of
// report.yaml laid over the user's config.yaml (report config get --merged),
// checks them against the plugin's strict schema, and applies the keys every
// checker shares: disable, enable, strict, ignore, and levels from rules:.
package settings

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/astr4liteEx/report/sdk"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/astr4liteEx/report-plugins/internal/reportcli"
)

// ReportFile is where a report keeps its settings, relative to its root.
const ReportFile = "report.yaml"

// Unusable is a setting the plugin can't work with: a wrong type, a value
// out of its enum. The plugin exits 3 with its message.
type Unusable struct {
	File    string // report.yaml, or the user's config.yaml
	Key     string // x-<command>.<path>
	Problem string
}

func (e *Unusable) Error() string {
	return fmt.Sprintf("%s: %s: %s", e.File, e.Key, e.Problem)
}

// Loaded is what Load learned besides the values.
type Loaded struct {
	Command string
	// Warnings are for stderr: each unknown key, which is ignored.
	Warnings []string
	// Rules are the levels report.yaml's rules: gives this command's rules,
	// keyed by full name (lint/MD033).
	Rules map[string]sdk.Level
	// Line is where x-<command> sits in report.yaml (0 when it has none), and
	// Rev is report.yaml's rev: where a settings problem points.
	Line int
	Rev  string

	report any // the report's own x-<command> section, to tell where a key came from
}

// Bad is an Unusable for the setting at x-<command>.<at...>, naming the
// file that set it: for a value the backend rejects that the schema can't
// catch (an unknown rumdl option).
func (l *Loaded) Bad(problem string, at ...string) *Unusable {
	return &Unusable{File: l.file(l.report, at), Key: l.key(at), Problem: problem}
}

// UserFile is the user's config file for command: $XDG_CONFIG_HOME, else
// ~/.config, then report/plugins/<command>/config.yaml.
func UserFile(command string) string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "report", "plugins", command, "config.yaml")
}

// Load reads command's merged settings into v, which holds the defaults:
// members the settings leave out keep them. schema is the plugin's strict
// schemas.config, the same bytes its --describe declares. An unknown key is
// a warning in Loaded; an unusable value is an *Unusable error; report failing
// is an *reportcli.Failed. Parse flags after Load, so they win.
func Load(ctx context.Context, command string, schema []byte, v any) (*Loaded, error) {
	member := "x-" + command
	cfg, err := reportcli.Config(ctx)
	if err != nil {
		return nil, err
	}
	l := &Loaded{Command: command, Rev: cfg.Rev, Rules: map[string]sdk.Level{}}
	if cfg.Lines != nil {
		if pos, ok := cfg.Lines.Keys[member]; ok {
			l.Line = pos.Line
		}
	}
	for rule, level := range cfg.Rules {
		if strings.HasPrefix(rule, command+"/") {
			l.Rules[rule] = level
		}
	}
	merged, err := mergedSection(ctx, member)
	if err != nil || merged == nil {
		return l, err
	}
	if raw, ok := cfg.Extra[member]; ok {
		l.report, _ = jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	}
	if err := l.check(schema, merged, l.report); err != nil {
		return l, err
	}
	if err := json.Unmarshal(merged, v); err != nil {
		return l, &Unusable{File: ReportFile, Key: member, Problem: err.Error()}
	}
	return l, nil
}

// mergedSection is x-<command> from report config get --merged, or nil.
func mergedSection(ctx context.Context, member string) (jsontext.Value, error) {
	res, err := sdk.Call(ctx, nil, "config", "get", "--merged", "--json", member)
	if err != nil {
		return nil, &reportcli.Failed{Args: []string{"config", "get", "--merged", member}, Code: -1, Why: err.Error()}
	}
	if res.Code != 0 {
		why := strings.TrimSpace(res.Stderr)
		if ps := res.Problems(); len(ps) > 0 {
			why = ps[0].Message
		}
		return nil, &reportcli.Failed{Args: []string{"config", "get", "--merged", member}, Code: res.Code, Why: why}
	}
	for _, rec := range res.Records {
		if rec.Kind != sdk.KindConfig {
			continue
		}
		var c sdk.Config
		if err := json.Unmarshal(rec.Raw, &c); err != nil {
			return nil, &reportcli.Failed{Args: []string{"config", "get", "--merged"}, Why: err.Error()}
		}
		if raw, ok := c.Extra[member]; ok && string(raw) != "null" {
			return raw, nil
		}
	}
	return nil, nil
}

var printer = message.NewPrinter(language.English)

// check validates the merged section: unknown keys become warnings, the
// first other error an Unusable. report is the report's own section, to
// tell which file a key came from.
func (l *Loaded) check(schema []byte, merged jsontext.Value, report any) error {
	sch, err := Compile(l.Command, schema)
	if err != nil {
		return err
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(merged))
	if err != nil {
		return &Unusable{File: ReportFile, Key: "x-" + l.Command, Problem: err.Error()}
	}
	verr, ok := errors.AsType[*jsonschema.ValidationError](sch.Validate(inst))
	if !ok {
		return nil
	}
	var unusable *Unusable
	for _, e := range leaves(verr) {
		if ap, ok := e.ErrorKind.(*kind.AdditionalProperties); ok {
			for _, prop := range ap.Properties {
				at := append(slices.Clone(e.InstanceLocation), prop)
				l.Warnings = append(l.Warnings, fmt.Sprintf("unknown setting %s in %s; ignored", l.key(at), l.file(report, at)))
			}
			continue
		}
		if unusable == nil {
			unusable = &Unusable{File: l.file(report, e.InstanceLocation), Key: l.key(e.InstanceLocation), Problem: e.ErrorKind.LocalizedString(printer)}
		}
	}
	if unusable != nil {
		return unusable
	}
	return nil
}

func (l *Loaded) key(at []string) string {
	return strings.Join(append([]string{"x-" + l.Command}, at...), ".")
}

// file is report.yaml when the report's section holds the value at, else the
// user's config file.
func (l *Loaded) file(report any, at []string) string {
	v := report
	for _, k := range at {
		switch t := v.(type) {
		case map[string]any:
			v = t[k]
		case []any:
			var i int
			if _, err := fmt.Sscan(k, &i); err != nil || i >= len(t) {
				return UserFile(l.Command)
			}
			v = t[i]
		default:
			return UserFile(l.Command)
		}
	}
	if v == nil && len(at) > 0 {
		return UserFile(l.Command)
	}
	if report == nil {
		return UserFile(l.Command)
	}
	return ReportFile
}

// leaves are the errors with no causes: the ones that say what's wrong.
func leaves(e *jsonschema.ValidationError) []*jsonschema.ValidationError {
	if len(e.Causes) == 0 {
		return []*jsonschema.ValidationError{e}
	}
	var out []*jsonschema.ValidationError
	for _, c := range e.Causes {
		out = append(out, leaves(c)...)
	}
	return out
}

// Compile compiles a plugin's schemas.config. A schema that doesn't compile
// is a bug in the plugin, which its tests catch.
func Compile(command string, schema []byte) (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return nil, fmt.Errorf("x-%s schema: %w", command, err)
	}
	c := jsonschema.NewCompiler()
	url := "urn:report-plugins:" + command + ":config"
	if err := c.AddResource(url, doc); err != nil {
		return nil, fmt.Errorf("x-%s schema: %w", command, err)
	}
	sch, err := c.Compile(url)
	if err != nil {
		return nil, fmt.Errorf("x-%s schema: %w", command, err)
	}
	return sch, nil
}
