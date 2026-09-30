package mcp

import (
	"errors"
	"testing"
)

func TestParseTunnelKey(t *testing.T) {
	kid, secret, err := ParseTunnelKey("ptk_ABC123_s3cr3t")
	if err != nil {
		t.Fatalf("ParseTunnelKey: %v", err)
	}
	if kid != "ABC123" || secret != "s3cr3t" {
		t.Fatalf("got kid %q secret %q", kid, secret)
	}
}

func TestParseTunnelKeyRejectsMalformed(t *testing.T) {
	for _, credential := range []string{
		"",
		"ptk",
		"ptk_only-an-id",
		"ptk__missing-id",
		"ptk_missing-secret_",
		"wrong_ABC123_s3cr3t",
	} {
		if _, _, err := ParseTunnelKey(credential); !errors.Is(err, ErrTunnelKeyInvalid) {
			t.Fatalf("ParseTunnelKey(%q) = %v, want ErrTunnelKeyInvalid", credential, err)
		}
	}
}

// Surrounding whitespace is tolerated, because a credential pasted into a
// configuration file or an environment variable often carries some.
func TestParseTunnelKeyTrimsWhitespace(t *testing.T) {
	kid, secret, err := ParseTunnelKey("  ptk_ABC123_s3cr3t\n")
	if err != nil {
		t.Fatalf("ParseTunnelKey: %v", err)
	}
	if kid != "ABC123" || secret != "s3cr3t" {
		t.Fatalf("got kid %q secret %q", kid, secret)
	}
}

// A generated secret is base64url, whose alphabet includes an underscore, so the
// round trip has to survive a secret containing the separator.
func TestFormatTunnelKeyRoundTrips(t *testing.T) {
	secret, err := GenerateTunnelKeySecret()
	if err != nil {
		t.Fatalf("GenerateTunnelKeySecret: %v", err)
	}
	gotKid, gotSecret, err := ParseTunnelKey(FormatTunnelKey("ABC123", secret))
	if err != nil {
		t.Fatalf("ParseTunnelKey: %v", err)
	}
	if gotKid != "ABC123" || gotSecret != secret {
		t.Fatalf("round trip gave kid %q secret %q", gotKid, gotSecret)
	}
}

func TestParseTunnelKeyKeepsUnderscoresInTheSecret(t *testing.T) {
	kid, secret, err := ParseTunnelKey("ptk_ABC123_has_underscores_in_it")
	if err != nil {
		t.Fatalf("ParseTunnelKey: %v", err)
	}
	if kid != "ABC123" || secret != "has_underscores_in_it" {
		t.Fatalf("got kid %q secret %q", kid, secret)
	}
}
