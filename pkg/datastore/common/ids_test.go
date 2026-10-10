package common

import "testing"

type testEntity struct{}

func init() {
	RegisterIDType[testEntity]("tst")
}

func TestParseIDRoundTrip(t *testing.T) {
	encoded := EntityID[testEntity](42).ExternalRepresentation()
	id, err := ParseID[testEntity](encoded)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if id != 42 {
		t.Fatalf("id = %d, want 42", id)
	}
}

// TestParseIDRejectsOtherKey parses an id encrypted with a different key. It
// fails, rather than returning some other id.
func TestParseIDRejectsOtherKey(t *testing.T) {
	defer SetIDKey(defaultIdKey)

	SetIDKey([16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16})
	encoded := EntityID[testEntity](42).ExternalRepresentation()

	SetIDKey(defaultIdKey)
	if id, err := ParseID[testEntity](encoded); err == nil {
		t.Fatalf("parse = %d, want an error", id)
	}
}
