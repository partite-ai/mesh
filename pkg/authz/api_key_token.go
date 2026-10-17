package authz

import "strings"

// apiKeyTokenPrefix starts an API key token: prt_ak_<key ID>_<secret>. Neither
// a key ID nor a secret holds an underscore.
const apiKeyTokenPrefix = "prt_ak_"

// FormatAPIKeyToken returns the token a caller sends to authenticate with an
// API key.
func FormatAPIKeyToken(kid, secret string) string {
	return apiKeyTokenPrefix + kid + "_" + secret
}

// parseAPIKeyToken splits a token into its key ID and secret. It reports false
// when the token is not an API key token.
func parseAPIKeyToken(token string) (kid, secret string, ok bool) {
	rest, ok := strings.CutPrefix(token, apiKeyTokenPrefix)
	if !ok {
		return "", "", false
	}
	kid, secret, _ = strings.Cut(rest, "_")
	return kid, secret, true
}
