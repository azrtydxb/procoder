package orbit_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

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
}

// proved by: dropping the CheckCompatibility call, or treating a newer
// minor as fatal.
func TestOrbitAPIVersion(t *testing.T) {
	t.Run("different major refuses naming both", func(t *testing.T) {
		s := orbittest.New(t)
		s.APIVersion = "1.0.0"
		_, err := open(t, s, s.URL, s.URL)
		if err == nil || !strings.Contains(err.Error(), "1.0.0") || !strings.Contains(err.Error(), "0.2.0") {
			t.Fatalf("want a refusal naming 1.0.0 and 0.2.0, got %v", err)
		}
	})
	t.Run("newer minor warns and continues", func(t *testing.T) {
		s := orbittest.New(t)
		s.APIVersion = "0.9.0"
		var warned []string
		conn, err := orbit.Open(context.Background(), s.Config(), s.Env(), "test", func(w string) { warned = append(warned, w) })
		if err != nil {
			t.Fatal(err)
		}
		if len(warned) != 1 || !strings.Contains(warned[0], "0.9.0") {
			t.Fatalf("want one warning naming 0.9.0, got %v", warned)
		}
		if conn.ProjectID != orbittest.ProjectID || conn.Types["story"] != "type-story" {
			t.Fatalf("project or types not resolved: %+v", conn)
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
