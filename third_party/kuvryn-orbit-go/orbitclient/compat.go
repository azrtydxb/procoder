package orbitclient

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Compatibility is the outcome of the version handshake.
type Compatibility struct {
	// ServerAPIVersion is the instance's apiVersion, empty when the server
	// does not report one.
	ServerAPIVersion string
	// MinCLIVersion is the oldest CLI the server accepts, empty when it does
	// not say.
	MinCLIVersion string
	// Warning is set when the server is newer than this client in its minor
	// version: the client works, but cannot use what the server added.
	Warning string
}

// IncompatibleError says the client and the server cannot work together.
type IncompatibleError struct{ Reason string }

func (e *IncompatibleError) Error() string { return "orbit: incompatible server: " + e.Reason }

// CheckCompatibility reads GET /api/v1/instance and compares it with this
// client. cliVersion is the calling program's own version (semver, or any
// other text to skip the minimum check, such as "dev").
//
//   - minCliVersion above cliVersion: IncompatibleError.
//   - apiVersion with another major version than SpecVersion: IncompatibleError.
//   - apiVersion with a newer minor version: Warning.
//
// A server that reports neither field is accepted.
func (c *Client) CheckCompatibility(ctx context.Context, cliVersion string) (Compatibility, error) {
	resp, err := c.Call(ctx, "getInstance", CallInput{})
	if err != nil {
		return Compatibility{}, err
	}
	var inst struct {
		APIVersion    string `json:"apiVersion"`
		MinCLIVersion string `json:"minCliVersion"`
	}
	if err := json.Unmarshal(resp.Body, &inst); err != nil {
		return Compatibility{}, fmt.Errorf("orbitclient: decode instance: %w", err)
	}
	return Compare(cliVersion, SpecVersion, inst.APIVersion, inst.MinCLIVersion)
}

// Compare is the rule CheckCompatibility applies, on versions already read.
func Compare(cliVersion, clientAPI, serverAPI, minCLI string) (Compatibility, error) {
	out := Compatibility{ServerAPIVersion: serverAPI, MinCLIVersion: minCLI}
	if cli, ok := parseSemver(cliVersion); ok {
		if floor, ok := parseSemver(minCLI); ok && cli.less(floor) {
			return out, &IncompatibleError{Reason: fmt.Sprintf("this CLI is version %s and the server requires at least %s; upgrade the CLI", cliVersion, minCLI)}
		}
	}
	srv, ok := parseSemver(serverAPI)
	mine, ok2 := parseSemver(clientAPI)
	if !ok || !ok2 {
		return out, nil
	}
	if srv[0] != mine[0] {
		return out, &IncompatibleError{Reason: fmt.Sprintf("the server speaks API %s and this client API %s", serverAPI, clientAPI)}
	}
	if srv[1] > mine[1] {
		out.Warning = fmt.Sprintf("the server speaks API %s, newer than this client's %s; upgrade the CLI to use everything the server offers", serverAPI, clientAPI)
	}
	return out, nil
}

type semver [3]int

func (a semver) less(b semver) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// parseSemver reads MAJOR.MINOR.PATCH, ignoring a leading v and any
// pre-release or build suffix.
func parseSemver(v string) (semver, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	var out semver
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return semver{}, false
		}
		out[i] = n
	}
	return out, true
}
