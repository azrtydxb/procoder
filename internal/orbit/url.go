package orbit

import (
	"errors"
	"fmt"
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
	envURL, err := config.OrbitOrigin(raw)
	if err != nil {
		return Target{}, fmt.Errorf("%s: %v", EnvURL, err)
	}
	cfgURL, err := config.OrbitOrigin(cfg.OrbitURL)
	if err != nil {
		return Target{}, fmt.Errorf("[backlog] orbit_url: %v", err)
	}
	if envURL != cfgURL {
		return Target{}, fmt.Errorf("%s (%s) is not [backlog] orbit_url (%s) — the token goes only where both agree",
			EnvURL, raw, cfg.OrbitURL)
	}
	return Target{URL: raw, Token: token}, nil
}

