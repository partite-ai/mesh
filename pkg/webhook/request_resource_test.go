package webhook

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/types"
)

func TestVerifySignature(t *testing.T) {
	ctx := context.Background()
	req := &requestResource{body: []byte(`{"a":1}`)}
	signedData := []types.SignedSegment{types.SignedSegmentBytes{Value: []byte("123.")}, types.SignedSegmentBody{}}
	message := []byte(`123.{"a":1}`)
	digest := sha256.Sum256(message)

	edPublic, edPrivate, _ := ed25519.GenerateKey(rand.Reader)
	ecPrivate, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	rsaPrivate, _ := rsa.GenerateKey(rand.Reader, 2048)

	ecSignature, _ := ecdsa.SignASN1(rand.Reader, ecPrivate, digest[:])
	pkcs1Signature, _ := rsa.SignPKCS1v15(rand.Reader, rsaPrivate, crypto.SHA256, digest[:])
	pssSignature, _ := rsa.SignPSS(rand.Reader, rsaPrivate, crypto.SHA256, digest[:], nil)

	ecDER, _ := x509.MarshalPKIXPublicKey(&ecPrivate.PublicKey)
	rsaPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: must(x509.MarshalPKIXPublicKey(&rsaPrivate.PublicKey))})

	tests := []struct {
		name      string
		algorithm types.SignatureAlgorithm
		publicKey []byte
		signature []byte
	}{
		{"ed25519 raw key", types.SignatureAlgorithmEd25519, edPublic, ed25519.Sign(edPrivate, message)},
		{"ecdsa DER key", types.SignatureAlgorithmEcdsaP256Sha256, ecDER, ecSignature},
		{"rsa pkcs1 PEM key", types.SignatureAlgorithmRsaPkcs1Sha256, rsaPEM, pkcs1Signature},
		{"rsa pss PEM key", types.SignatureAlgorithmRsaPssSha256, rsaPEM, pssSignature},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ok, err := req.VerifySignature(ctx, tt.algorithm, tt.publicKey, signedData, tt.signature)
			if err != nil || !ok {
				t.Fatalf("valid signature: ok = %v, err = %v", ok, err)
			}
			tampered := append([]byte{}, tt.signature...)
			tampered[len(tampered)-1] ^= 1
			ok, err = req.VerifySignature(ctx, tt.algorithm, tt.publicKey, signedData, tampered)
			if err != nil || ok {
				t.Fatalf("tampered signature: ok = %v, err = %v", ok, err)
			}
		})
	}

	if _, err := req.VerifySignature(ctx, types.SignatureAlgorithmRsaPkcs1Sha256, ecDER, signedData, pkcs1Signature); err == nil {
		t.Error("an ecdsa key was accepted for an rsa signature")
	}
}

// An RSA key larger than maxRSAKeyBits is refused before any verification,
// which would take time quadratic in its size and can't be interrupted.
func TestVerifySignatureRefusesALargeRSAKey(t *testing.T) {
	req := &requestResource{body: []byte(`{"a":1}`)}
	modulus := make([]byte, maxRSAKeyBits/8+1)
	if _, err := rand.Read(modulus); err != nil {
		t.Fatal(err)
	}
	modulus[0] |= 0x80
	modulus[len(modulus)-1] |= 1
	key := &rsa.PublicKey{N: new(big.Int).SetBytes(modulus), E: 65537}
	signature := make([]byte, len(modulus))
	for _, publicKey := range [][]byte{
		x509.MarshalPKCS1PublicKey(key),
		pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: must(x509.MarshalPKIXPublicKey(key))}),
	} {
		for _, algorithm := range []types.SignatureAlgorithm{types.SignatureAlgorithmRsaPkcs1Sha256, types.SignatureAlgorithmRsaPssSha256} {
			ok, err := req.VerifySignature(context.Background(), algorithm, publicKey, []types.SignedSegment{types.SignedSegmentBody{}}, signature)
			if ok || err == nil || !strings.Contains(err.Error(), "larger than 8192 bits") {
				t.Errorf("algorithm %d: ok = %v, err = %v; want the key refused", algorithm, ok, err)
			}
		}
	}
}

// An ed25519 check joins the signed data, so it is limited to
// maxSignedDataBytes. The largest body with a short prefix is under it.
func TestEd25519SignedDataIsLimited(t *testing.T) {
	ctx := context.Background()
	req := &requestResource{body: make([]byte, WebhookHandlerMaxBodySizeBytes)}
	body := types.SignedSegmentBody{}
	edPublic, edPrivate, _ := ed25519.GenerateKey(rand.Reader)

	prefix := []byte("1700000000.")
	signature := ed25519.Sign(edPrivate, append(prefix, req.body...))
	ok, err := req.VerifySignature(ctx, types.SignatureAlgorithmEd25519, edPublic, []types.SignedSegment{types.SignedSegmentBytes{Value: prefix}, body}, signature)
	if !ok || err != nil {
		t.Errorf("prefix and body: ok = %v, err = %v; want verified", ok, err)
	}

	ok, err = req.VerifySignature(ctx, types.SignatureAlgorithmEd25519, edPublic, []types.SignedSegment{body, body, body}, signature)
	if ok || err == nil || !strings.Contains(err.Error(), "signed data is larger than") {
		t.Errorf("body three times: ok = %v, err = %v; want refused", ok, err)
	}
}

// Checks that hash the signed data take any amount of it.
func TestHashedSignedDataIsNotLimited(t *testing.T) {
	ctx := context.Background()
	req := &requestResource{body: make([]byte, WebhookHandlerMaxBodySizeBytes)}
	body := types.SignedSegmentBody{}
	thrice := []types.SignedSegment{body, body, body}
	message := bytes.Repeat(req.body, 3)

	mac := hmac.New(sha256.New, []byte("key"))
	mac.Write(message)
	ok, err := req.VerifyHmac(ctx, types.HmacAlgorithmSha256, []byte("key"), thrice, mac.Sum(nil))
	if !ok || err != nil {
		t.Errorf("hmac: ok = %v, err = %v; want verified", ok, err)
	}

	ecPrivate, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	digest := sha256.Sum256(message)
	signature, _ := ecdsa.SignASN1(rand.Reader, ecPrivate, digest[:])
	ok, err = req.VerifySignature(ctx, types.SignatureAlgorithmEcdsaP256Sha256, must(x509.MarshalPKIXPublicKey(&ecPrivate.PublicKey)), thrice, signature)
	if !ok || err != nil {
		t.Errorf("ecdsa: ok = %v, err = %v; want verified", ok, err)
	}
}

// Hashing stops when the handler call ends, however many segments are left.
func TestHashingStopsWhenTheCallEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := &requestResource{body: []byte(`{"a":1}`)}
	signedData := []types.SignedSegment{types.SignedSegmentBody{}}
	ecPrivate, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)

	if _, err := req.VerifyHmac(ctx, types.HmacAlgorithmSha256, []byte("key"), signedData, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("hmac: err = %v, want context.Canceled", err)
	}
	if _, err := req.VerifySignature(ctx, types.SignatureAlgorithmEcdsaP256Sha256, must(x509.MarshalPKIXPublicKey(&ecPrivate.PublicKey)), signedData, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("ecdsa: err = %v, want context.Canceled", err)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
