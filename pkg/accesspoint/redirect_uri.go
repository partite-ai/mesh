package accesspoint

import (
	"errors"
	"net"
	"net/url"
	"slices"
)

// CheckRedirectURI reports why uri can't be a client's redirect URI, or nil
// when it can. It must be https, or http to a loopback address for a client
// running on the user's machine (RFC 8252 7.3), and have no fragment.
func CheckRedirectURI(uri string) error {
	u, err := url.Parse(uri)
	if err != nil || !u.IsAbs() || u.Host == "" {
		return errors.New("a redirect URI must be an absolute URL")
	}
	if u.Fragment != "" || u.RawFragment != "" {
		return errors.New("a redirect URI may not have a fragment")
	}
	if u.User != nil {
		return errors.New("a redirect URI may not have a user name or password")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopback(u.Hostname()) {
			return nil
		}
		return errors.New("a redirect URI must be https, or http to localhost or a loopback address")
	}
	return errors.New("a redirect URI must be https, or http to localhost or a loopback address")
}

// redirectURIAllowed reports whether a client with the redirect URIs
// registered may be sent back to uri. A URI matches exactly, except that a
// loopback URI matches on any port, since a client on the user's machine
// picks a free port when it starts (RFC 8252 7.3).
func redirectURIAllowed(registered []string, uri string) bool {
	if slices.Contains(registered, uri) {
		return true
	}
	given, err := url.Parse(uri)
	if err != nil || given.Scheme != "http" || !isLoopback(given.Hostname()) {
		return false
	}
	return slices.ContainsFunc(registered, func(r string) bool {
		allowed, err := url.Parse(r)
		if err != nil || allowed.Scheme != "http" || !isLoopback(allowed.Hostname()) {
			return false
		}
		return allowed.Hostname() == given.Hostname() &&
			allowed.EscapedPath() == given.EscapedPath() &&
			allowed.RawQuery == given.RawQuery &&
			given.Fragment == ""
	})
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
