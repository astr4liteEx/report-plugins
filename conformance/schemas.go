package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	rptschema "github.com/astr4liteEx/report/schema"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Schemas checks records against report's published JSON Schemas, from the report
// version in go.mod (which a test holds equal to the versions pin).
type Schemas struct {
	byKind map[string]*jsonschema.Schema
}

func loadSchemas(root string) (*Schemas, error) {
	c := jsonschema.NewCompiler()
	ids := map[string]string{} // kind -> $id
	add := func(path string, b []byte) error {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		id, _ := doc.(map[string]any)["$id"].(string)
		if id == "" {
			return fmt.Errorf("%s: no $id", path)
		}
		if err := c.AddResource(id, doc); err != nil {
			return err
		}
		ids[strings.TrimSuffix(path, ".schema.json")] = id
		return nil
	}
	// The shared base-kind schemas live in chainkit; report keeps only its own.
	for _, kind := range []string{"command", "problem", "version"} {
		file := kind + ".schema.json"
		var b []byte
		var err error
		for _, dir := range []string{"../chainkit/schema", "../../../../chainkit/schema"} {
			if b, err = os.ReadFile(filepath.Join(root, dir, file)); err == nil {
				break
			}
		}
		if err != nil {
			return nil, fmt.Errorf("shared %s: %w", file, err)
		}
		if err := add(file, b); err != nil {
			return nil, err
		}
	}
	err := fs.WalkDir(rptschema.Files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(rptschema.Files, path)
		if err != nil {
			return err
		}
		return add(path, b)
	})
	if err != nil {
		return nil, err
	}
	s := &Schemas{byKind: map[string]*jsonschema.Schema{}}
	for kind, id := range ids {
		sch, err := c.Compile(id)
		if err != nil {
			return nil, fmt.Errorf("schema %s: %w", kind, err)
		}
		s.byKind[kind] = sch
	}
	return s, nil
}

// Check validates one record line. A kind report has no schema for (a
// plugin's own x- kind) passes when it is a JSON object with a kind.
func (s *Schemas) Check(line []byte) (kind string, err error) {
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(line))
	if err != nil {
		return "", fmt.Errorf("not JSON: %w", err)
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return "", fmt.Errorf("not a JSON object")
	}
	kind, _ = obj["kind"].(string)
	if kind == "" {
		return "", fmt.Errorf("no kind")
	}
	sch, ok := s.byKind[kind]
	if !ok {
		if strings.HasPrefix(kind, "x-") {
			return kind, nil
		}
		return kind, fmt.Errorf("unknown kind %q", kind)
	}
	if err := sch.Validate(v); err != nil {
		return kind, fmt.Errorf("%s record: %v", kind, oneLine(err.Error()))
	}
	return kind, nil
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
