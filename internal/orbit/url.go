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

// Bind reads the credential and its destination, and checks the
// destination against the repository's orbit_url.
//
// The credential comes from PROCODER_ORBIT_TOKEN, with PROCODER_ORBIT_URL
// naming where it may go. When the token is unset it comes from the
// operating system's keychain, stored under this repository's binding
// (Account), so each repository on a machine reads its own project's
// credential; PROCODER_ORBIT_URL is then optional, and must agree if set.
//
// The binding defends against one thing: an edit to a repository file
// (config.toml) redirecting the token to another host. From the
// environment, both halves must agree; from the keychain, the account is
// derived from orbit_url itself, so an edited orbit_url finds no credential.
// It does not defend against an environment the agent itself controls —
// whoever sets both variables, or writes the keychain, decides where the
// token goes — and the docs say so.
func Bind(cfg config.Config, env func(string) string) (Target, error) {
	token, raw := strings.TrimSpace(env(EnvToken)), strings.TrimSpace(env(EnvURL))
	// A repository not yet bound to an Orbit (a migration's first run) has
	// no orbit_url to key the keychain on: only the environment can serve.
	if strings.TrimSpace(cfg.OrbitURL) == "" {
		if token == "" {
			return Target{}, errors.New(EnvToken + " is not set — Orbit mode needs an agent credential in it")
		}
		if raw == "" {
			return Target{}, errors.New(EnvURL + " is not set — it must name the same Orbit as [backlog] orbit_url")
		}
	}
	cfgURL, err := config.OrbitOrigin(cfg.OrbitURL)
	if err != nil {
		return Target{}, fmt.Errorf("[backlog] orbit_url: %v", err)
	}
	if raw != "" {
		envURL, err := config.OrbitOrigin(raw)
		if err != nil {
			return Target{}, fmt.Errorf("%s: %v", EnvURL, err)
		}
		if envURL != cfgURL {
			return Target{}, fmt.Errorf("%s (%s) is not [backlog] orbit_url (%s) — the token goes only where both agree",
				EnvURL, raw, cfg.OrbitURL)
		}
	}
	if token != "" {
		if raw == "" {
			return Target{}, errors.New(EnvURL + " is not set — it must name the same Orbit as [backlog] orbit_url")
		}
		return Target{URL: raw, Token: token}, nil
	}
	account, err := Account(cfg)
	if err != nil {
		return Target{}, err
	}
	stored, err := Keyring(account)
	if err != nil {
		return Target{}, fmt.Errorf("%s is not set, and the stored credential for %s could not be read: %v", EnvToken, account, err)
	}
	if stored == "" {
		return Target{}, fmt.Errorf("%s is not set and no credential is stored for %s — `procoder orbit login` prints the command that stores one",
			EnvToken, account)
	}
	return Target{URL: cfg.OrbitURL, Token: stored}, nil
}
