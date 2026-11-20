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

// An encoded ID is checked for its type's prefix and its length, without
// being decoded, so an ID encoded with another key is accepted.
func TestParseEncodedIDChecksPrefixAndLength(t *testing.T) {
	defer SetIDKey(defaultIdKey)

	SetIDKey([16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16})
	other := EntityID[testEntity](42).Encode()
	SetIDKey(defaultIdKey)

	if encoded, err := ParseEncodedID[testEntity](string(other)); err != nil || encoded != other {
		t.Errorf("an ID encoded with another key = %q, %v, want it accepted", encoded, err)
	}
	if _, err := other.Decode(); err == nil {
		t.Error("decoding an ID encoded with another key succeeded")
	}
	for _, bad := range []string{"no-prefix", "xyz_" + string(other)[len("tst_"):], "tst_short"} {
		if _, err := ParseEncodedID[testEntity](bad); err == nil {
			t.Errorf("ParseEncodedID(%q) succeeded, want an error", bad)
		}
	}
	if id, err := EntityID[testEntity](42).Encode().Decode(); err != nil || id != 42 {
		t.Errorf("Decode() = %d, %v, want 42", id, err)
	}
}
