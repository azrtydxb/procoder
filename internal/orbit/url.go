package orbit

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"procoder/internal/config"
)

// Target is where the token may go, and the token.
type Target struct {
	URL   string
	Token string
}

// Bind reads the credential and its destination from the environment and
// checks the destination against the repository's orbit_url.
//
// The binding defends against one thing: an edit to a repository file
// (config.toml) redirecting the token to another host. Both halves must
// agree, and only the environment holds the token. It does not defend
// against an environment the agent itself controls — whoever sets both
// variables decides where the token goes — and the docs say so.
func Bind(cfg config.Config, env func(string) string) (Target, error) {
	token := strings.TrimSpace(env(EnvToken))
	if token == "" {
		return Target{}, errors.New(EnvToken + " is not set — Orbit mode needs an agent credential in it")
	}
	raw := strings.TrimSpace(env(EnvURL))
	if raw == "" {
		return Target{}, errors.New(EnvURL + " is not set — it must name the same Orbit as [backlog] orbit_url")
	}
	envURL, err := origin(raw)
	if err != nil {
		return Target{}, fmt.Errorf("%s: %v", EnvURL, err)
	}
	cfgURL, err := origin(cfg.OrbitURL)
	if err != nil {
		return Target{}, fmt.Errorf("[backlog] orbit_url: %v", err)
	}
	if envURL != cfgURL {
		return Target{}, fmt.Errorf("%s (%s) is not [backlog] orbit_url (%s) — the token goes only where both agree",
			EnvURL, raw, cfg.OrbitURL)
	}
	return Target{URL: raw, Token: token}, nil
}

// origin is the comparable form of an Orbit base URL: scheme and host
// lower-cased, the scheme's default port made explicit, the path without a
// trailing slash. Userinfo, a query or a fragment refuse outright; plain
// http is accepted only to a loopback address.
func origin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%q is not a URL", raw)
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", fmt.Errorf("%q carries userinfo, a query or a fragment", raw)
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	switch scheme {
	case "https":
		if port == "" {
			port = "443"
		}
	case "http":
		if !config.IsLoopback(host) {
			return "", fmt.Errorf("%q is plain http to a host that is not this machine — use https", raw)
		}
		if port == "" {
			port = "80"
		}
	default:
		return "", fmt.Errorf("%q is not an http(s) URL", raw)
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return scheme + "://" + host + ":" + port + strings.TrimRight(u.EscapedPath(), "/"), nil
}
