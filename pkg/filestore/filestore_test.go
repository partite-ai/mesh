package filestore

import "testing"

func TestDescriptionValidate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		desc    Description
		wantErr bool
	}{
		{"global ok", Description{Name: "uploads", Scope: ScopeGlobal}, false},
		{"conversation ok", Description{Name: "uploads", Scope: ScopeConversation, ConversationID: "c1"}, false},
		{"missing name", Description{Scope: ScopeGlobal}, true},
		{"unknown scope", Description{Name: "uploads"}, true},
		{"global with conv id", Description{Name: "uploads", Scope: ScopeGlobal, ConversationID: "c1"}, true},
		{"conversation missing conv id", Description{Name: "uploads", Scope: ScopeConversation}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.desc.Validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
