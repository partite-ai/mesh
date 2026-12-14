package webhook

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"hash"
	"math/big"
	"net/http"
	"sort"

	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/types"
	"github.com/partite-ai/watigo/component"
)

// requestResource backs the request resource a handler receives. The host
// keeps a pointer to it so it can read the body after the handler returns.
type requestResource struct {
	method string
	url    string
	header http.Header
	body   []byte
}

// A request method that can't do what the handler asked panics, which
// traps the handler.

func (r *requestResource) Method(ctx context.Context) string {
	return r.method
}

func (r *requestResource) Url(ctx context.Context) string {
	return r.url
}

func (r *requestResource) Header(ctx context.Context, name string) component.Option[string] {
	values := r.header.Values(name)
	if len(values) == 0 {
		return component.None[string]()
	}
	return component.Some(values[0])
}

func (r *requestResource) Headers(ctx context.Context) []struct{ F0, F1 string } {
	names := make([]string, 0, len(r.header))
	for name := range r.header {
		names = append(names, name)
	}
	sort.Strings(names)

	var headers []struct{ F0, F1 string }
	for _, name := range names {
		for _, value := range r.header[name] {
			headers = append(headers, struct{ F0, F1 string }{name, value})
		}
	}
	return headers
}

func (r *requestResource) Body(ctx context.Context) []uint8 {
	return bytes.Clone(r.body)
}

func (r *requestResource) SetBody(ctx context.Context, body []uint8) {
	if len(body) > WebhookHandlerMaxBodySizeBytes {
		panic(fmt.Errorf("body is larger than %d bytes", WebhookHandlerMaxBodySizeBytes))
	}
	r.body = bytes.Clone(body)
}

func (r *requestResource) VerifyHmac(ctx context.Context, algorithm types.HmacAlgorithm, key []uint8, signedData []types.SignedSegment, expected []uint8) bool {
	ok, err := r.verifyHmac(ctx, algorithm, key, signedData, expected)
	if err != nil {
		panic(err)
	}
	return ok
}

func (r *requestResource) VerifySignature(ctx context.Context, algorithm types.SignatureAlgorithm, publicKey []uint8, signedData []types.SignedSegment, signature []uint8) bool {
	ok, err := r.verifySignature(ctx, algorithm, publicKey, signedData, signature)
	if err != nil {
		panic(err)
	}
	return ok
}

func (r *requestResource) verifyHmac(ctx context.Context, algorithm types.HmacAlgorithm, key []uint8, signedData []types.SignedSegment, expected []uint8) (bool, error) {
	var newHash func() hash.Hash
	switch algorithm {
	case types.HmacAlgorithmSha1:
		newHash = sha1.New
	case types.HmacAlgorithmSha256:
		newHash = sha256.New
	case types.HmacAlgorithmSha512:
		newHash = sha512.New
	default:
		return false, fmt.Errorf("unknown hmac algorithm %d", algorithm)
	}

	mac := hmac.New(newHash, key)
	if err := r.writeSignedData(ctx, mac, signedData); err != nil {
		return false, err
	}
	return hmac.Equal(mac.Sum(nil), expected), nil
}

// maxRSAKeyBits is the largest RSA key VerifySignature takes, the same as
// crypto/tls takes.
const maxRSAKeyBits = 8192

func (r *requestResource) verifySignature(ctx context.Context, algorithm types.SignatureAlgorithm, publicKey []uint8, signedData []types.SignedSegment, signature []uint8) (bool, error) {
	edKey := ed25519.PublicKey(publicKey)
	var parsedKey any
	if algorithm != types.SignatureAlgorithmEd25519 || len(publicKey) != ed25519.PublicKeySize {
		var err error
		parsedKey, err = parsePublicKey(publicKey)
		if err != nil {
			return false, err
		}
	}
	// RSA verification takes time quadratic in the size of the key, and a
	// host call can't be interrupted, so a handler could pass a key of
	// megabytes and hold a CPU for hours.
	if rsaKey, ok := parsedKey.(*rsa.PublicKey); ok && rsaKey.N.BitLen() > maxRSAKeyBits {
		return false, fmt.Errorf("the rsa key is larger than %d bits", maxRSAKeyBits)
	}

	switch algorithm {
	case types.SignatureAlgorithmEd25519:
		if parsedKey != nil {
			var ok bool
			if edKey, ok = parsedKey.(ed25519.PublicKey); !ok {
				return false, errors.New("public key is not an ed25519 key")
			}
		}
		message, err := r.joinSignedData(signedData)
		if err != nil {
			return false, err
		}
		return ed25519.Verify(edKey, message, signature), nil

	case types.SignatureAlgorithmEcdsaP256Sha256:
		ecKey, ok := parsedKey.(*ecdsa.PublicKey)
		if !ok {
			return false, errors.New("public key is not an ecdsa key")
		}
		digest, err := r.signedDataSHA256(ctx, signedData)
		if err != nil {
			return false, err
		}
		// Senders use either ASN.1 DER or the raw 64 byte r || s form.
		if len(signature) == 64 {
			rValue := new(big.Int).SetBytes(signature[:32])
			sValue := new(big.Int).SetBytes(signature[32:])
			return ecdsa.Verify(ecKey, digest, rValue, sValue), nil
		}
		return ecdsa.VerifyASN1(ecKey, digest, signature), nil

	case types.SignatureAlgorithmRsaPkcs1Sha256:
		rsaKey, ok := parsedKey.(*rsa.PublicKey)
		if !ok {
			return false, errors.New("public key is not an rsa key")
		}
		digest, err := r.signedDataSHA256(ctx, signedData)
		if err != nil {
			return false, err
		}
		return rsa.VerifyPKCS1v15(rsaKey, crypto.SHA256, digest, signature) == nil, nil

	case types.SignatureAlgorithmRsaPssSha256:
		rsaKey, ok := parsedKey.(*rsa.PublicKey)
		if !ok {
			return false, errors.New("public key is not an rsa key")
		}
		digest, err := r.signedDataSHA256(ctx, signedData)
		if err != nil {
			return false, err
		}
		return rsa.VerifyPSS(rsaKey, crypto.SHA256, digest, signature, nil) == nil, nil

	default:
		return false, fmt.Errorf("unknown signature algorithm %d", algorithm)
	}
}

// writeSignedData writes the signed data to a hash, a segment at a time, so
// a body named many times is never copied. Hashing it still takes time, so
// it stops once ctx, the handler call's, is done.
func (r *requestResource) writeSignedData(ctx context.Context, h hash.Hash, signedData []types.SignedSegment) error {
	for _, segment := range signedData {
		if err := ctx.Err(); err != nil {
			return err
		}
		switch segment := segment.(type) {
		case types.SignedSegmentBytes:
			h.Write(segment.Value)
		case types.SignedSegmentBody:
			h.Write(r.body)
		}
	}
	return nil
}

func (r *requestResource) signedDataSHA256(ctx context.Context, signedData []types.SignedSegment) ([]byte, error) {
	digest := sha256.New()
	if err := r.writeSignedData(ctx, digest, signedData); err != nil {
		return nil, err
	}
	return digest.Sum(nil), nil
}

// maxSignedDataBytes is the most signed data an ed25519 check takes. It
// takes the message whole, so the data is joined, and a body segment costs
// the handler a few bytes but the host the whole body. Senders sign the body
// and a few short values such as a timestamp.
const maxSignedDataBytes = 2 * WebhookHandlerMaxBodySizeBytes

// joinSignedData is the signed data as one message, for ed25519.
func (r *requestResource) joinSignedData(signedData []types.SignedSegment) ([]byte, error) {
	var message []byte
	for _, segment := range signedData {
		var part []byte
		switch segment := segment.(type) {
		case types.SignedSegmentBytes:
			part = segment.Value
		case types.SignedSegmentBody:
			part = r.body
		}
		if len(message)+len(part) > maxSignedDataBytes {
			return nil, fmt.Errorf("the signed data is larger than %d bytes", maxSignedDataBytes)
		}
		message = append(message, part...)
	}
	return message, nil
}

// parsePublicKey accepts an SPKI public key as DER or PEM, or a PKCS #1 RSA
// public key.
func parsePublicKey(publicKey []byte) (any, error) {
	if block, _ := pem.Decode(publicKey); block != nil {
		publicKey = block.Bytes
	}
	if parsedKey, err := x509.ParsePKIXPublicKey(publicKey); err == nil {
		return parsedKey, nil
	}
	if rsaKey, err := x509.ParsePKCS1PublicKey(publicKey); err == nil {
		return rsaKey, nil
	}
	return nil, errors.New("public key is not a valid SPKI or PKCS #1 key")
}

// configResource backs the config resource a handler receives.
type configResource struct {
	values  map[string]string
	secrets map[string]string
}

func (c *configResource) Get(ctx context.Context, key string) component.Option[string] {
	value, ok := c.values[key]
	if !ok {
		return component.None[string]()
	}
	return component.Some(value)
}

func (c *configResource) Secret(ctx context.Context, name string) component.Option[string] {
	value, ok := c.secrets[name]
	if !ok {
		return component.None[string]()
	}
	return component.Some(value)
}
