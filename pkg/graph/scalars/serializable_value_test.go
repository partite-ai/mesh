package scalars

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/serializable"
)

func TestSerializableValueJSONNumbers(t *testing.T) {
	const input = `{"id":42,"fraction":0.125,"nested":[1e3,null]}`
	var decoded any
	decoder := json.NewDecoder(strings.NewReader(input))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		t.Fatal(err)
	}
	value, err := UnmarshalSerializableValue(context.Background(), decoded)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := serializable.AppendRawJSON(nil, value)
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if err := json.Unmarshal([]byte(input), &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("numeric JSON changed: %s", encoded)
	}
	if _, err := UnmarshalSerializableValue(context.Background(), json.Number("1e1000")); err == nil {
		t.Fatal("unrepresentable number accepted")
	}
}
