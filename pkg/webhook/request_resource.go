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
)

// requestResource backs the request resource a handler receives. The host
// keeps a pointer to it so it can read the body after the handler returns.
type requestResource struct {
	method string
	url    string
	header http.Header
	body   []byte
}

func (r *requestResource) Method(ctx context.Context) (string, error) {
	return r.method, nil
}

func (r *requestResource) URL(ctx context.Context) (string, error) {
	return r.url, nil
}

func (r *requestResource) Header(ctx context.Context, name string) (types.OptionString, error) {
	values := r.header.Values(name)
	if len(values) == 0 {
		return types.NoneString(), nil
	}
	return types.SomeString(values[0]), nil
}

func (r *requestResource) Headers(ctx context.Context) ([]types.TupleStringString, error) {
	names := make([]string, 0, len(r.header))
	for name := range r.header {
		names = append(names, name)
	}
	sort.Strings(names)

	var headers []types.TupleStringString
	for _, name := range names {
		for _, value := range r.header[name] {
			headers = append(headers, types.TupleStringString{F0: name, F1: value})
		}
	}
	return headers, nil
}

func (r *requestResource) Body(ctx context.Context) ([]uint8, error) {
	return bytes.Clone(r.body), nil
}

func (r *requestResource) SetBody(ctx context.Context, body []uint8) error {
	if len(body) > WebhookHandlerMaxBodySizeBytes {
		return fmt.Errorf("body is larger than %d bytes", WebhookHandlerMaxBodySizeBytes)
	}
	r.body = bytes.Clone(body)
	return nil
}

func (r *requestResource) VerifyHmac(ctx context.Context, algorithm types.HmacAlgorithm, key []uint8, signedData []types.SignedSegment, expected []uint8) (bool, error) {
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
	mac.Write(r.joinSignedData(signedData))
	return hmac.Equal(mac.Sum(nil), expected), nil
}

// maxRSAKeyBits is the largest RSA key VerifySignature takes, the same as
// crypto/tls takes.
const maxRSAKeyBits = 8192

func (r *requestResource) VerifySignature(ctx context.Context, algorithm types.SignatureAlgorithm, publicKey []uint8, signedData []types.SignedSegment, signature []uint8) (bool, error) {
	message := r.joinSignedData(signedData)

	if algorithm == types.SignatureAlgorithmEd25519 && len(publicKey) == ed25519.PublicKeySize {
		return ed25519.Verify(ed25519.PublicKey(publicKey), message, signature), nil
	}

	parsedKey, err := parsePublicKey(publicKey)
	if err != nil {
		return false, err
	}
	// RSA verification takes time quadratic in the size of the key, and a
	// host call can't be interrupted, so a handler could pass a key of
	// megabytes and hold a CPU for hours.
	if rsaKey, ok := parsedKey.(*rsa.PublicKey); ok && rsaKey.N.BitLen() > maxRSAKeyBits {
		return false, fmt.Errorf("the rsa key is larger than %d bits", maxRSAKeyBits)
	}

	switch algorithm {
	case types.SignatureAlgorithmEd25519:
		edKey, ok := parsedKey.(ed25519.PublicKey)
		if !ok {
			return false, errors.New("public key is not an ed25519 key")
		}
		return ed25519.Verify(edKey, message, signature), nil

	case types.SignatureAlgorithmEcdsaP256Sha256:
		ecKey, ok := parsedKey.(*ecdsa.PublicKey)
		if !ok {
			return false, errors.New("public key is not an ecdsa key")
		}
		digest := sha256.Sum256(message)
		// Senders use either ASN.1 DER or the raw 64 byte r || s form.
		if len(signature) == 64 {
			rValue := new(big.Int).SetBytes(signature[:32])
			sValue := new(big.Int).SetBytes(signature[32:])
			return ecdsa.Verify(ecKey, digest[:], rValue, sValue), nil
		}
		return ecdsa.VerifyASN1(ecKey, digest[:], signature), nil

	case types.SignatureAlgorithmRsaPkcs1Sha256:
		rsaKey, ok := parsedKey.(*rsa.PublicKey)
		if !ok {
			return false, errors.New("public key is not an rsa key")
		}
		digest := sha256.Sum256(message)
		return rsa.VerifyPKCS1v15(rsaKey, crypto.SHA256, digest[:], signature) == nil, nil

	case types.SignatureAlgorithmRsaPssSha256:
		rsaKey, ok := parsedKey.(*rsa.PublicKey)
		if !ok {
			return false, errors.New("public key is not an rsa key")
		}
		digest := sha256.Sum256(message)
		return rsa.VerifyPSS(rsaKey, crypto.SHA256, digest[:], signature, nil) == nil, nil

	default:
		return false, fmt.Errorf("unknown signature algorithm %d", algorithm)
	}
}

func (r *requestResource) joinSignedData(signedData []types.SignedSegment) []byte {
	var message []byte
	for _, segment := range signedData {
		switch segment := segment.(type) {
		case types.SignedSegmentBytes:
			message = append(message, segment.Value...)
		case types.SignedSegmentBody:
			message = append(message, r.body...)
		}
	}
	return message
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

func (c *configResource) Get(ctx context.Context, key string) (types.OptionString, error) {
	value, ok := c.values[key]
	if !ok {
		return types.NoneString(), nil
	}
	return types.SomeString(value), nil
}

func (c *configResource) Secret(ctx context.Context, name string) (types.OptionString, error) {
	value, ok := c.secrets[name]
	if !ok {
		return types.NoneString(), nil
	}
	return types.SomeString(value), nil
}
