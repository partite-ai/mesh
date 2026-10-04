package mcp

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func definitionFromJSON(t *testing.T, raw string) (*ToolDefinition, error) {
	t.Helper()
	tool, err := decodeTool(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	return toolDefinitionFromMCP(tool)
}

const personSchema = `{"type":"object","properties":{"person":{"type":"string"},"other":{"type":"string"},"message":{"type":"string"}}}`

func TestResourceParametersAreReadFromMeta(t *testing.T) {
	definition, err := definitionFromJSON(t, `{"name":"compare","inputSchema":`+personSchema+`,
		"_meta":{"com.partite/resources":{"person":"Text/Vnd.Example.Person; charset=utf-8","other":["image/*","application/pdf"]}}}`)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"person": {"text/vnd.example.person"},
		"other":  {"image/*", "application/pdf"},
	}
	if !reflect.DeepEqual(definition.ResourceParameters, want) {
		t.Errorf("resource parameters are %v; want %v", definition.ResourceParameters, want)
	}
}

func TestAToolWithoutTheAnnotationHasNoResourceParameters(t *testing.T) {
	definition, err := definitionFromJSON(t, `{"name":"echo","inputSchema":`+personSchema+`,"_meta":{"other.vendor/key":1}}`)
	if err != nil {
		t.Fatal(err)
	}
	if definition.ResourceParameters != nil {
		t.Errorf("resource parameters are %v; want none", definition.ResourceParameters)
	}
}

func TestAnInvalidAnnotationIsRefused(t *testing.T) {
	cases := map[string]string{
		"not an object":         `"text/plain"`,
		"not a parameter":       `{"missing":"text/plain"}`,
		"not a media type":      `{"person":"person"}`,
		"neither type nor list": `{"person":7}`,
		"an empty list":         `{"person":[]}`,
	}
	for name, annotation := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := definitionFromJSON(t, `{"name":"bad","inputSchema":`+personSchema+`,"_meta":{"com.partite/resources":`+annotation+`}}`)
			if err == nil || !strings.Contains(err.Error(), "bad") {
				t.Errorf("toolDefinitionFromMCP returned %v; want an error naming the tool", err)
			}
		})
	}
}
