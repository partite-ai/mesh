package serializable

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/partite-ai/optional"
)

func Test(t *testing.T) {
	original := &TMap{
		Properties: []TProperty{
			{
				Name:        "foo",
				Type:        &TBool{},
				Description: "foo",
				Required:    true,
			},
			{
				Name:        "bar",
				Type:        &TString{MinLength: Optional[int]{Value: 1, Set: true}},
				Description: "bar",
			},
			{
				Name:        "baz",
				Type:        &TNumber[VInt]{Minimum: Optional[VInt]{Value: 0, Set: true}, Maximum: Optional[VInt]{Value: 100, Set: true}},
				Description: "baz",
			},
			{
				Name:        "qux",
				Type:        &TList{Items: &TString{MinLength: Optional[int]{Value: 1, Set: true}}},
				Description: "qux",
			},
			{
				Name: "quux",
				Type: &TMap{
					Properties: []TProperty{
						{
							Name:        "corge",
							Type:        &TBool{},
							Description: "corge",
						},
					},
				},
				Description: "quux",
			},
			{
				Name: "quuz",
				Type: &TNumber[VFloat]{
					Minimum: Optional[VFloat]{Value: 0, Set: true},
					Maximum: Optional[VFloat]{Value: 100, Set: true},
				},
				Description: "quuz",
			},
		},
		AdditionalProperties: optional.Optional[bool]{},
	}

	schema := JsonSchemaFromType(original)
	serialized, err := json.Marshal(schema)
	if err != nil {
		t.Errorf("error: %v", err)
	}
	t.Log("Serialized schema:", string(serialized))
	restoredSchema, err := TypeFromJsonSchema(bytes.NewReader(serialized))
	if err != nil {
		t.Errorf("error: %v", err)
	}

	if !original.Equal(restoredSchema) {
		t.Errorf("schemas are not equal")
	}
}
