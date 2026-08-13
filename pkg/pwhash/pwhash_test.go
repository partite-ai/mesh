package pwhash

import (
	"testing"
)

func TestGenerateHashAndVerifyHash(t *testing.T) {
	tests := []struct {
		name           string
		credentialType CredentialType
	}{
		{"Password", CredentialTypePassword},
		{"APIKey", CredentialTypeAPIKey},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			password := []byte("testpassword123")

			hash, err := GenerateHash(password, tt.credentialType)
			if err != nil {
				t.Fatalf("GenerateHash failed: %v", err)
			}
			if len(hash) == 0 {
				t.Fatal("Generated hash is empty")
			}

			// Should verify and return the same hash (no upgrade needed)
			verifiedHash, err := VerifyHash(password, hash, tt.credentialType)
			if err != nil {
				t.Fatalf("VerifyHash failed: %v", err)
			}
			if verifiedHash != nil {
				t.Error("VerifyHash should return nil if parameters are current")
			}

			// Wrong password should fail
			_, err = VerifyHash([]byte("wrongpassword"), hash, tt.credentialType)
			if err == nil {
				t.Error("VerifyHash should fail for wrong password")
			}
		})
	}
}

func TestVerifyHash_Upgrade(t *testing.T) {
	tests := []struct {
		name           string
		credentialType CredentialType
	}{
		{"Password", CredentialTypePassword},
		{"APIKey", CredentialTypeAPIKey},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			password := []byte("upgradeMe!")
			// Generate a hash with current params
			oldParams := *currentHashParameters[tt.credentialType]
			oldParams.m = 8192 // Simulate old parameters by changing memory cost

			oldHash, err := generateHashWithParams(&oldParams, password)
			if err != nil {
				t.Fatalf("GenerateHash failed: %v", err)
			}

			// Now verify, should trigger upgrade (i.e., return a new hash)
			newHash, err := VerifyHash(password, oldHash, tt.credentialType)
			if err != nil {
				t.Fatalf("VerifyHash (upgrade) failed: %v", err)
			}

			// NOTE: currently don't support upgrading API Key hashes
			if tt.credentialType != CredentialTypeAPIKey && newHash == nil {
				t.Error("VerifyHash should return a new hash if parameters are outdated")
			}
		})
	}
}
