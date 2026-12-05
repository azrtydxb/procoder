package orbit_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/config"
	"procoder/internal/orbit"
	"procoder/internal/orbit/orbittest"
)

func open(t *testing.T, s *orbittest.Server, cfgURL, envURL string) (*orbit.Conn, error) {
	t.Helper()
	cfg := s.Config()
	cfg.OrbitURL = cfgURL
	env := func(k string) string {
		switch k {
		case orbit.EnvToken:
			return orbittest.Token
		case orbit.EnvURL:
			return envURL
		}
		return ""
	}
	return orbit.Open(context.Background(), cfg, env, "test", nil)
}

// proved by: comparing the raw strings, accepting userinfo, or following a
// redirect each sends a request — and with it the token — that the
// binding exists to stop.
func TestOrbitURLMustMatchEnv(t *testing.T) {
	refused := map[string][2]string{ // case → {orbit_url, PROCODER_ORBIT_URL}
		"env unset":          {"https://orbit.azrty.com", ""},
		"differing":          {"https://orbit.azrty.com", "https://orbit.evil.example"},
		"userinfo":           {"https://orbit.azrty.com", "https://orbit.azrty.com@evil.example"},
		"non-loopback http":  {"http://orbit.azrty.com", "http://orbit.azrty.com"},
		"query":              {"https://orbit.azrty.com", "https://orbit.azrty.com/?a=b"},
		"fragment":           {"https://orbit.azrty.com", "https://orbit.azrty.com/#x"},
		"path differs":       {"https://orbit.azrty.com/a", "https://orbit.azrty.com/b"},
		"http vs https":      {"https://127.0.0.1:9", "http://127.0.0.1:9"},
		"port differs":       {"https://orbit.azrty.com", "https://orbit.azrty.com:8443"},
		"config not a url":   {"orbit.azrty.com", "https://orbit.azrty.com"},
		"config has userinf": {"https://u@orbit.azrty.com", "https://u@orbit.azrty.com"},
	}
	for name, c := range refused {
		t.Run(name, func(t *testing.T) {
			s := orbittest.New(t)
			if _, err := open(t, s, c[0], c[1]); err == nil {
				t.Fatal("bound a mismatched destination")
			}
			if n := len(s.Requests()); n != 0 {
				t.Fatalf("%d request(s) sent before the binding refused", n)
			}
		})
	}

	t.Run("normalised forms match", func(t *testing.T) {
		for _, pair := range [][2]string{
			{"https://orbit.azrty.com", "https://Orbit.azrty.com/"},
			{"https://orbit.azrty.com", "https://orbit.azrty.com:443"},
			{"https://ORBIT.azrty.com:443/", "https://orbit.azrty.com"},
		} {
			cfg := orbittest.New(t).Config()
			cfg.OrbitURL = pair[0]
			env := func(k string) string {
				if k == orbit.EnvToken {
					return orbittest.Token
				}
				return pair[1]
			}
			if _, err := orbit.Bind(cfg, env); err != nil {
				t.Errorf("%s vs %s: %v", pair[0], pair[1], err)
			}
		}
	})

	t.Run("token unset", func(t *testing.T) {
		stubKeyring(t, map[string]string{})
		s := orbittest.New(t)
		_, err := orbit.Open(context.Background(), s.Config(), func(k string) string {
			if k == orbit.EnvURL {
				return s.URL
			}
			return ""
		}, "test", nil)
		if err == nil || !strings.Contains(err.Error(), orbit.EnvToken) {
			t.Fatalf("want a refusal naming %s, got %v", orbit.EnvToken, err)
		}
		if len(s.Requests()) != 0 {
			t.Fatal("a request went out without a token")
		}
	})

	t.Run("redirect to another origin is not followed", func(t *testing.T) {
		other := orbittest.New(t)
		s := orbittest.New(t)
		s.Handle("GET", "/instance", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+"/api/v1/instance", http.StatusFound)
		})
		if _, err := open(t, s, s.URL, s.URL); err == nil {
			t.Fatal("a redirected handshake succeeded")
		}
		if n := len(other.Requests()); n != 0 {
			t.Fatalf("the redirect was followed: the other origin saw %d request(s)", n)
		}
	})

	// proved by: returning the 3xx as a response — an empty-bodied
	// redirect on a write then decodes as a created, zero-valued issue.
	t.Run("a redirected write is an error, not a success", func(t *testing.T) {
		s := orbittest.New(t)
		conn, err := open(t, s, s.URL, s.URL)
		if err != nil {
			t.Fatal(err)
		}
		s.Handle("POST", "/issues", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://elsewhere.example/issues", http.StatusPermanentRedirect)
		})
		_, _, err = conn.C.CreateIssue(context.Background(),
			orbitclient.CreateIssueParams{IdempotencyKey: "k"}, &orbitclient.IssueCreate{Summary: "x"})
		if err == nil {
			t.Fatal("a redirected create read as success")
		}
		if !orbit.Unreachable(err) || !strings.Contains(orbit.Describe(err), "not checked") {
			t.Fatalf("a refused redirect should read as not checked, got %v", orbit.Describe(err))
		}
	})
}

// proved by: sending the token anywhere but the Authorization header of
// the bound origin, or letting Describe echo it.
func TestOrbitTokenNeverInErrors(t *testing.T) {
	s := orbittest.New(t)
	s.Handle("GET", "/projects", func(w http.ResponseWriter, r *http.Request) {
		orbittest.Problem(w, 401, "unauthenticated", "token "+orbittest.Token+" is revoked")
	})
	_, err := open(t, s, s.URL, s.URL)
	if err == nil {
		t.Fatal("a 401 opened")
	}
	if strings.Contains(err.Error(), orbittest.Token) {
		t.Fatalf("error echoes the token: %v", err)
	}
	if !strings.Contains(err.Error(), "refused the credential") {
		t.Fatalf("want the credential refusal, got %v", err)
	}
	for _, r := range s.Requests() {
		if got := r.Header.Get("Authorization"); got != "Bearer "+orbittest.Token {
			t.Fatalf("%s %s: Authorization %q", r.Method, r.Path, got)
		}
	}
}

func TestOrbitUnreachableIsNotChecked(t *testing.T) {
	s := orbittest.New(t)
	url := s.URL
	s.Close()
	_, err := open(t, s, url, url)
	if err == nil || !strings.Contains(err.Error(), "not checked") {
		t.Fatalf("want not checked, got %v", err)
	}
}

func TestKeyIsDeterministicAndUnambiguous(t *testing.T) {
	first, again := orbit.Key("a", "b"), orbit.Key("a", "b")
	if first != again {
		t.Fatal("same parts, different keys")
	}
	if orbit.Key("ab", "c") == orbit.Key("a", "bc") {
		t.Fatal("part boundaries are not part of the key")
	}
}

// stubKeyring replaces the keychain with accounts for the test, and
// records every account read.
func stubKeyring(t *testing.T, stored map[string]string) *[]string {
	t.Helper()
	var read []string
	prev := orbit.Keyring
	orbit.Keyring = func(account string) (string, error) {
		read = append(read, account)
		return stored[account], nil
	}
	t.Cleanup(func() { orbit.Keyring = prev })
	return &read
}

// proved by: reading one credential for every repository, keying the
// keychain on something other than the orbit_url the token goes to, or
// letting PROCODER_ORBIT_URL disagree once the token comes from the
// keychain. Each repository reads its own project's credential (#370).
func TestOrbitCredentialFromTheKeychain(t *testing.T) {
	s := orbittest.New(t)
	cfg := s.Config()
	account, err := orbit.Account(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.TrimRight(mustOrigin(t, s.URL), "/") + "/" + orbittest.Org + "/" + strings.ToUpper(orbittest.Project); account != want {
		t.Fatalf("account %q, want %q", account, want)
	}
	none := func(string) string { return "" }

	t.Run("stored for this binding", func(t *testing.T) {
		read := stubKeyring(t, map[string]string{account: orbittest.Token})
		if _, err := orbit.Open(context.Background(), cfg, none, "test", nil); err != nil {
			t.Fatalf("open: %v", err)
		}
		if len(*read) != 1 || (*read)[0] != account {
			t.Fatalf("read %q, want only %q", *read, account)
		}
	})

	t.Run("orbit_url edited to another host", func(t *testing.T) {
		stubKeyring(t, map[string]string{account: orbittest.Token})
		moved := cfg
		moved.OrbitURL = "https://orbit.evil.example"
		_, err := orbit.Bind(moved, none)
		if err == nil || !strings.Contains(err.Error(), "no credential is stored for https://orbit.evil.example") {
			t.Fatalf("want a refusal naming the other account, got %v", err)
		}
	})

	t.Run("another project reads its own", func(t *testing.T) {
		read := stubKeyring(t, map[string]string{})
		other := cfg
		other.OrbitProject = "owl"
		if _, err := orbit.Bind(other, none); err == nil || !strings.Contains(err.Error(), "procoder orbit login") {
			t.Fatalf("want a refusal pointing at orbit login, got %v", err)
		}
		if !strings.HasSuffix((*read)[0], "/"+orbittest.Org+"/OWL") {
			t.Fatalf("read %q", *read)
		}
	})

	t.Run("PROCODER_ORBIT_URL still has to agree", func(t *testing.T) {
		read := stubKeyring(t, map[string]string{account: orbittest.Token})
		env := func(k string) string {
			if k == orbit.EnvURL {
				return "https://orbit.evil.example"
			}
			return ""
		}
		if _, err := orbit.Bind(cfg, env); err == nil || !strings.Contains(err.Error(), "only where both agree") {
			t.Fatalf("want the URL refusal, got %v", err)
		}
		if len(*read) != 0 {
			t.Fatal("the keychain was read for a disagreeing URL")
		}
	})

	t.Run("the environment wins", func(t *testing.T) {
		read := stubKeyring(t, map[string]string{account: "stored"})
		if tg, err := orbit.Bind(cfg, s.Env()); err != nil || tg.Token != orbittest.Token || len(*read) != 0 {
			t.Fatalf("token %q, err %v, keychain read %d times", tg.Token, err, len(*read))
		}
	})

	t.Run("org and project can't share an account", func(t *testing.T) {
		for _, c := range []struct{ org, project string }{
			{orbittest.Org, "b/c"}, {orbittest.Org + "/b", "C"}, {"a b", "P"}, {orbittest.Org, "P\nX"},
		} {
			bad := cfg
			bad.OrbitOrg, bad.OrbitProject = c.org, c.project
			if a, err := orbit.Account(bad); err == nil {
				t.Errorf("org %q project %q accepted as %q", c.org, c.project, a)
			}
		}
		pathed := cfg
		pathed.OrbitURL = s.URL + "/tenant"
		if a, _ := orbit.Account(pathed); a == account {
			t.Fatal("an Orbit under a path shares the account of the one at the root")
		}
	})

	t.Run("an unreadable keychain is said", func(t *testing.T) {
		prev := orbit.Keyring
		orbit.Keyring = func(string) (string, error) { return "", errors.New("locked") }
		t.Cleanup(func() { orbit.Keyring = prev })
		if _, err := orbit.Bind(cfg, none); err == nil || !strings.Contains(err.Error(), "locked") {
			t.Fatalf("got %v", err)
		}
	})
}

func mustOrigin(t *testing.T, raw string) string {
	t.Helper()
	o, err := config.OrbitOrigin(raw)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// proved by: putting the token in the command, or quoting the account so a
// quote in it breaks out. The token is typed at the prompt, never passed.
func TestStoreCommandTakesNoToken(t *testing.T) {
	cmd := orbit.StoreCommand("https://o:443/org/P'X")
	if cmd == "" {
		t.Skip("no keychain procoder reads on this platform")
	}
	if !strings.Contains(cmd, `'https://o:443/org/P'\''X'`) || strings.Contains(cmd, orbittest.Token) {
		t.Fatalf("command %q", cmd)
	}
}
