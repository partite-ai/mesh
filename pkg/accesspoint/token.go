package accesspoint

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lestrrat-go/jwx/v3/jwa"
	"github.com/lestrrat-go/jwx/v3/jwk"
	"github.com/lestrrat-go/jwx/v3/jws"
	"github.com/lestrrat-go/jwx/v3/jwt"

	"github.com/partite-ai/mesh/pkg/credential"
)

// ErrInvalidToken reports a token an access point does not accept.
var ErrInvalidToken = errors.New("invalid token")

// ErrIssuerUnreachable reports a token whose issuer's key set can't be
// fetched, and isn't held from before, so the token can't be checked for now.
var ErrIssuerUnreachable = errors.New("the token's issuer can't be reached")

// ReservedClaims are set by mesh on the tokens it issues, so a client's claims
// may not name them.
var ReservedClaims = []string{"iss", "sub", "aud", "exp", "nbf", "iat", "jti"}

// maxKeysTriedWithoutKid is the most keys a token that names none is checked
// against. Checking a signature costs, so a token with no kid is refused when
// its issuer has more keys than this; one that names its key is checked
// against that key alone.
const maxKeysTriedWithoutKid = 16

// maxInlineKeySetKeys and maxInlineKeySetBytes bound a key set given inline
// for an issuer. An inline set is parsed on every request, and issuers have a
// few keys.
const (
	maxInlineKeySetKeys  = 16
	maxInlineKeySetBytes = 64 * 1024
)

// maxRSAKeyBits is the largest RSA modulus a key that checks tokens may have.
// Checking a signature costs more the larger the key, and issuers use keys of
// 2048 to 4096 bits. Go refuses a public exponent over 2^31-1 itself.
const maxRSAKeyBits = 8192

// rsaKeyTooLarge reports whether key is an RSA key with a modulus over
// maxRSAKeyBits.
func rsaKeyTooLarge(key jwk.Key) bool {
	rsaKey, ok := key.(interface{ N() ([]byte, bool) })
	if !ok {
		return false
	}
	n, _ := rsaKey.N()
	return new(big.Int).SetBytes(n).BitLen() > maxRSAKeyBits
}

// CheckInlineKeySet reports whether encoded is a key set an issuer may be
// given inline: a JSON Web Key Set with at least one key and no more than the
// bounds allow.
func CheckInlineKeySet(encoded []byte) error {
	if len(encoded) > maxInlineKeySetBytes {
		return fmt.Errorf("jwks must be at most %d KB", maxInlineKeySetBytes/1024)
	}
	set, err := jwk.Parse(encoded)
	if err != nil || set.Len() == 0 {
		return errors.New("jwks must be a JSON Web Key Set with at least one key")
	}
	if set.Len() > maxInlineKeySetKeys {
		return fmt.Errorf("jwks may have at most %d keys", maxInlineKeySetKeys)
	}
	for i := range set.Len() {
		if key, _ := set.Key(i); rsaKeyTooLarge(key) {
			return fmt.Errorf("jwks may have RSA keys of at most %d bits", maxRSAKeyBits)
		}
	}
	return nil
}

// Caller is who a checked token says is calling.
type Caller struct {
	Issuer  string
	Subject string
	Claims  map[string]any
}

// issueClientToken signs a token for a client of the access point at
// accessPointURL.
func issueClientToken(key credential.SigningKey, accessPointURL string, client *Client, now time.Time) (string, error) {
	tok := jwt.New()
	for name, value := range client.Claims {
		if slices.Contains(ReservedClaims, name) {
			continue
		}
		if err := tok.Set(name, value); err != nil {
			return "", err
		}
	}
	jti := make([]byte, 16)
	if _, err := rand.Read(jti); err != nil {
		return "", err
	}
	for name, value := range map[string]any{
		jwt.IssuerKey:     accessPointURL,
		jwt.SubjectKey:    client.ClientID,
		jwt.AudienceKey:   []string{accessPointURL},
		jwt.IssuedAtKey:   now,
		jwt.NotBeforeKey:  now,
		jwt.ExpirationKey: now.Add(client.TokenLifetime),
		jwt.JwtIDKey:      hex.EncodeToString(jti),
	} {
		if err := tok.Set(name, value); err != nil {
			return "", err
		}
	}
	jwkKey, err := signingJWK(key)
	if err != nil {
		return "", err
	}
	signed, err := jwt.Sign(tok, jwt.WithKey(jwa.HS256(), jwkKey))
	if err != nil {
		return "", err
	}
	return string(signed), nil
}

func signingJWK(key credential.SigningKey) (jwk.Key, error) {
	jwkKey, err := jwk.Import(key.Secret)
	if err != nil {
		return nil, err
	}
	if err := jwkKey.Set(jwk.KeyIDKey, key.ID); err != nil {
		return nil, err
	}
	if err := jwkKey.Set(jwk.AlgorithmKey, jwa.HS256()); err != nil {
		return nil, err
	}
	return jwkKey, nil
}

// Verifier checks the tokens presented to access points.
type Verifier struct {
	keySets     *keySetCache
	credentials credential.Service
}

// NewVerifier returns a Verifier that fetches issuers' key sets with
// httpClient and reads access points' signing keys from credentials.
func NewVerifier(httpClient *http.Client, credentials credential.Service) *Verifier {
	return &Verifier{keySets: newKeySetCache(httpClient), credentials: credentials}
}

// Verify checks a token from one of issuers. A token that does not check is
// ErrInvalidToken.
func (v *Verifier) Verify(ctx context.Context, issuers []Issuer, token string, now time.Time) (*Caller, error) {
	unverified, err := jwt.ParseInsecure([]byte(token))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	iss, _ := unverified.Issuer()
	i := slices.IndexFunc(issuers, func(issuer Issuer) bool { return issuer.Issuer == iss })
	if iss == "" || i < 0 {
		return nil, fmt.Errorf("%w: issuer %q is not trusted", ErrInvalidToken, iss)
	}
	issuer := issuers[i]
	kid := tokenKeyID(token)
	set, err := v.keySet(ctx, issuer, kid, now)
	if err != nil {
		return nil, err
	}
	// A token that names its key is checked against that key alone, and one
	// that names none against every key of a small set. A key too large to
	// check cheaply checks no token.
	candidates := jwk.NewSet()
	if kid != "" {
		key, ok := set.LookupKeyID(kid)
		if !ok {
			return nil, fmt.Errorf("%w: issuer %q has no key %q", ErrInvalidToken, iss, kid)
		}
		if rsaKeyTooLarge(key) {
			return nil, fmt.Errorf("%w: key %q of issuer %q is an RSA key over %d bits", ErrInvalidToken, kid, iss, maxRSAKeyBits)
		}
		if err := candidates.AddKey(key); err != nil {
			return nil, err
		}
	} else {
		if set.Len() > maxKeysTriedWithoutKid {
			return nil, fmt.Errorf("%w: the token names no key, and issuer %q has more than %d", ErrInvalidToken, iss, maxKeysTriedWithoutKid)
		}
		for i := range set.Len() {
			key, _ := set.Key(i)
			if rsaKeyTooLarge(key) {
				continue
			}
			if err := candidates.AddKey(key); err != nil {
				return nil, err
			}
		}
	}

	verified, err := jwt.Parse([]byte(token),
		jwt.WithKeySet(candidates, jws.WithInferAlgorithmFromKey(true), jws.WithRequireKid(false)),
		jwt.WithValidate(true),
		jwt.WithIssuer(iss),
		jwt.WithRequiredClaim(jwt.ExpirationKey),
		jwt.WithRequiredClaim(jwt.SubjectKey),
		jwt.WithAcceptableSkew(time.Minute),
		jwt.WithClock(jwt.ClockFunc(func() time.Time { return now })),
	)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	if audience := issuer.Audience; audience != "" {
		aud, _ := verified.Audience()
		if !slices.ContainsFunc(aud, func(a string) bool { return a == audience || strings.HasPrefix(a, audience+"/") }) {
			return nil, fmt.Errorf("%w: audience is not %q", ErrInvalidToken, audience)
		}
	}
	sub, _ := verified.Subject()
	if sub == "" {
		return nil, fmt.Errorf("%w: no subject", ErrInvalidToken)
	}
	claims, err := tokenClaims(token)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	return &Caller{Issuer: iss, Subject: sub, Claims: claims}, nil
}

// keySet returns the keys that check an issuer's tokens at now.
func (v *Verifier) keySet(ctx context.Context, issuer Issuer, kid string, now time.Time) (jwk.Set, error) {
	switch {
	case issuer.JwksURL != "":
		return v.keySets.keySet(ctx, issuer.JwksURL, kid, now)
	case issuer.SigningKeys != nil:
		keys, err := v.credentials.SigningKeys(ctx, *issuer.SigningKeys)
		if err != nil {
			return nil, err
		}
		set := jwk.NewSet()
		for _, key := range keys.Checking(now) {
			jwkKey, err := signingJWK(key)
			if err != nil {
				return nil, err
			}
			if err := set.AddKey(jwkKey); err != nil {
				return nil, err
			}
		}
		return set, nil
	default:
		// A set saved before inline sets were bounded is refused before it is
		// parsed, since it is parsed on every request.
		if len(issuer.JWKS) > maxInlineKeySetBytes {
			return nil, fmt.Errorf("%w: issuer %q has an inline key set over %d KB", ErrInvalidToken, issuer.Issuer, maxInlineKeySetBytes/1024)
		}
		return jwk.Parse(issuer.JWKS)
	}
}

// tokenKeyID returns the kid in a token's header, if it has one.
func tokenKeyID(token string) string {
	msg, err := jws.Parse([]byte(token))
	if err != nil || len(msg.Signatures()) == 0 {
		return ""
	}
	kid, _ := msg.Signatures()[0].ProtectedHeaders().KeyID()
	return kid
}

// tokenClaims decodes the claims of a token whose signature has been checked.
func tokenClaims(token string) (map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("not a compact token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, err
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, err
	}
	return claims, nil
}
