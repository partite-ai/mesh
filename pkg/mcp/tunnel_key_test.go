package mcp

import (
	"errors"
	"testing"
)

func TestParseTunnelKey(t *testing.T) {
	kid, secret, legacy, err := ParseTunnelKey("prt_tk_ABC123_s3cr3t")
	if err != nil {
		t.Fatalf("ParseTunnelKey: %v", err)
	}
	if kid != "ABC123" || secret != "s3cr3t" || legacy {
		t.Fatalf("got kid %q secret %q legacy %v", kid, secret, legacy)
	}
}

// The ptk_ prefix is deprecated but still accepted.
func TestParseTunnelKeyAcceptsLegacyPrefix(t *testing.T) {
	kid, secret, legacy, err := ParseTunnelKey("ptk_ABC123_s3cr3t")
	if err != nil {
		t.Fatalf("ParseTunnelKey: %v", err)
	}
	if kid != "ABC123" || secret != "s3cr3t" || !legacy {
		t.Fatalf("got kid %q secret %q legacy %v", kid, secret, legacy)
	}
}

func TestParseTunnelKeyRejectsMalformed(t *testing.T) {
	for _, credential := range []string{
		"",
		"prt_tk",
		"prt_tk_only-an-id",
		"prt_tk__missing-id",
		"prt_tk_missing-secret_",
		"ptk",
		"ptk_only-an-id",
		"prt_ak_ABC123_s3cr3t",
		"wrong_ABC123_s3cr3t",
	} {
		if _, _, _, err := ParseTunnelKey(credential); !errors.Is(err, ErrTunnelKeyInvalid) {
			t.Fatalf("ParseTunnelKey(%q) = %v, want ErrTunnelKeyInvalid", credential, err)
		}
	}
}

// Surrounding whitespace is tolerated, because a credential pasted into a
// configuration file or an environment variable often carries some.
func TestParseTunnelKeyTrimsWhitespace(t *testing.T) {
	kid, secret, _, err := ParseTunnelKey("  prt_tk_ABC123_s3cr3t\n")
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
	gotKid, gotSecret, _, err := ParseTunnelKey(FormatTunnelKey("ABC123", secret))
	if err != nil {
		t.Fatalf("ParseTunnelKey: %v", err)
	}
	if gotKid != "ABC123" || gotSecret != secret {
		t.Fatalf("round trip gave kid %q secret %q", gotKid, gotSecret)
	}
}

func TestParseTunnelKeyKeepsUnderscoresInTheSecret(t *testing.T) {
	kid, secret, _, err := ParseTunnelKey("prt_tk_ABC123_has_underscores_in_it")
	if err != nil {
		t.Fatalf("ParseTunnelKey: %v", err)
	}
	if kid != "ABC123" || secret != "has_underscores_in_it" {
		t.Fatalf("got kid %q secret %q", kid, secret)
	}
}
