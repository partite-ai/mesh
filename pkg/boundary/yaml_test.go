package boundary

import (
	"bytes"
	"encoding/json"

	"gopkg.in/yaml.v3"
)

// CompileYAML compiles a boundary written as YAML, which reads more easily in
// a test than a Definition. A field the Definition doesn't have is an error,
// so a mistyped test fails rather than testing less.
func CompileYAML(id, source string) (*Boundary, error) {
	var written any
	if err := yaml.Unmarshal([]byte(source), &written); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(written)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	var definition Definition
	if err := decoder.Decode(&definition); err != nil {
		return nil, err
	}
	return Compile(id, &definition)
}
