package filestore

import "testing"

func TestNamespaceValidate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ns      Namespace
		wantErr bool
	}{
		{"one segment", Namespace{"uploads"}, false},
		{"several segments", Namespace{"conversations", "c1", "42"}, false},
		{"none", nil, true},
		{"an empty segment", Namespace{"conversations", "", "42"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.ns.Validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
