package webhook

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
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

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
