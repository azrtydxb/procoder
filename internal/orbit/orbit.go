// Package orbit is the only place procoder talks to Kuvryn Orbit (spec
// orbit-backend). It binds the credential to the URL it may be sent to,
// builds the published Go client, checks the server's API version once per
// command, resolves the configured project and its issue types, and turns
// Orbit's problems into sentences that never carry the token.
//
// Nothing here decides what a command does with Orbit; internal/orbitcmd
// does that. This package only answers "can we talk to the Orbit this
// repository names, as whom, and in which project".
package orbit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/config"
)

// The environment variables the credential and its destination come from.
// Never config.toml: a file an agent can edit must not decide where the
// token goes.
const (
	EnvToken = "PROCODER_ORBIT_TOKEN"
	EnvURL   = "PROCODER_ORBIT_URL"
)

// RequestTimeout bounds every request (spec: 10 s per request).
const RequestTimeout = 10 * time.Second

// The issue-type keys procoder's kinds map to. A project without one of
// them cannot hold that kind, and that is said before anything is written.
var requiredTypes = []string{"epic", "story", "bug", "task"}

// Conn is an open, checked connection to one Orbit project.
type Conn struct {
	C          *orbitclient.Client
	Org        string
	ProjectKey string
	ProjectID  string
	BoardID    string
	// Types maps an issue-type key (epic, story, bug, task) to its ID.
	Types map[string]string
	// URL is the bound Orbit base URL, for printing links.
	URL string
	// APIVersion is the API version the server reported ("" when it did not).
	APIVersion string
}

// Open binds the credential, builds the client, and checks the server and
// the project. cliVersion names procoder in the User-Agent.
//
// A server on a different major API version is an error. A server newer
// only in its minor version is not reported at all: the client library
// rates that compatible (orbitclient.Compare: "the client works, but cannot
// use what the server added"), and procoder uses only what it was built
// against. A newer client arrives as a dependency update on main and ships
// with the next release that carries a real change; warning on every
// command until then made each Orbit minor release a procoder release.
func Open(ctx context.Context, cfg config.Config, env func(string) string, cliVersion string) (*Conn, error) {
	t, err := Bind(cfg, env)
	if err != nil {
		return nil, err
	}
	hc := &http.Client{
		Timeout: RequestTimeout,
		// The API never redirects. Following one could carry the bearer
		// token to a host nobody bound it to — and handing the 3xx back as
		// a response would read a redirected write, whose body is empty,
		// as a success. It is an error, reported as not checked.
		CheckRedirect: func(r *http.Request, _ []*http.Request) error {
			return errors.New("Orbit answered with a redirect to " + r.URL.Host + "; procoder does not follow redirects")
		},
	}
	c, err := orbitclient.New(t.URL, cfg.OrbitOrg,
		orbitclient.WithToken(t.Token),
		orbitclient.WithHTTPClient(hc),
		orbitclient.WithUserAgent("procoder/"+cliVersion))
	if err != nil {
		return nil, errors.New("Orbit: " + Redact(err.Error()))
	}
	// "procoder-<v>" is not semver on purpose: minCliVersion is about
	// Orbit's own CLI, and comparing procoder's version against it would
	// refuse or pass for reasons that have nothing to do with the API.
	compat, err := c.CheckCompatibility(ctx, "procoder-"+cliVersion)
	if err != nil {
		var inc *orbitclient.IncompatibleError
		if errors.As(err, &inc) {
			return nil, errors.New("Orbit refused: " + inc.Reason)
		}
		return nil, errors.New(Describe(err))
	}
	conn := &Conn{APIVersion: compat.ServerAPIVersion, C: c, Org: cfg.OrbitOrg, ProjectKey: cfg.OrbitProject, BoardID: cfg.OrbitBoard,
		Types: map[string]string{}, URL: strings.TrimRight(t.URL, "/")}
	if conn.ProjectID, err = findProject(ctx, c, cfg.OrbitProject); err != nil {
		return nil, err
	}
	if err := conn.loadTypes(ctx); err != nil {
		return nil, err
	}
	return conn, nil
}

// findProject resolves a project key to its ID. getProject takes only an
// ID, so the key is found by listing — the list is small and read once.
func findProject(ctx context.Context, c *orbitclient.Client, key string) (string, error) {
	projects, err := Pages(func(cur *string) ([]orbitclient.Project, string, error) {
		page, _, err := c.ListProjects(ctx, orbitclient.ListProjectsParams{Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
	if err != nil {
		return "", errors.New(Describe(err))
	}
	for _, p := range projects {
		if strings.EqualFold(p.Key, key) {
			return p.Id, nil
		}
	}
	return "", fmt.Errorf("Orbit: no project %s in this organization that the credential can see", key)
}

func (conn *Conn) loadTypes(ctx context.Context) error {
	types, err := Pages(func(cur *string) ([]orbitclient.IssueType, string, error) {
		page, _, err := conn.C.ListIssueTypes(ctx, orbitclient.ListIssueTypesParams{Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
	if err != nil {
		return errors.New(Describe(err))
	}
	for _, t := range types {
		conn.Types[t.Key] = t.Id
	}
	var missing []string
	for _, k := range requiredTypes {
		if conn.Types[k] == "" {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("Orbit: the organization has no issue type %s — procoder needs epic, story, bug and task",
			strings.Join(missing, ", "))
	}
	return nil
}

// Key is an Idempotency-Key: the hex SHA-256 of the parts, joined with a
// NUL so that ("ab","c") and ("a","bc") differ. Deterministic on purpose —
// a retry of the same intent must present the same key.
func Key(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:])
}
