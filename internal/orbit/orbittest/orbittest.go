// Package orbittest is a fake Kuvryn Orbit for procoder's tests: an
// httptest server that answers the handshake (instance, project, issue
// types) by itself, routes everything else to handlers a test registers,
// and records every request so a test can assert what was — and was not —
// sent. Never a real Orbit: the spec forbids tests that reach one.
package orbittest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	pathpkg "path"
	"strings"
	"sync"
	"testing"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/config"
)

// The fixed identities the fake serves.
const (
	Org       = "org-1"
	ProjectID = "11111111-1111-1111-1111-111111111111"
	Project   = "PROC"
	Board     = "22222222-2222-2222-2222-222222222222"
	Token     = "orb_agt_testTOKENnotForPrinting"
)

// Request is one request the fake received.
type Request struct {
	Method string
	Path   string // without the /api/v1/organizations/<org> prefix where it had one
	Query  string
	Header http.Header
	Body   []byte
}

// JSON decodes the request body into v, failing the test when it cannot.
func (r Request) JSON(t testing.TB, v any) {
	t.Helper()
	if err := json.Unmarshal(r.Body, v); err != nil {
		t.Fatalf("%s %s: body is not JSON: %v\n%s", r.Method, r.Path, err, r.Body)
	}
}

// Server is the fake.
type Server struct {
	*httptest.Server
	// APIVersion is what /instance reports.
	APIVersion string

	mu       sync.Mutex
	requests []Request
	routes   map[string]http.HandlerFunc
	drops    map[string]int // "METHOD /path" → responses still to lose
	throttle map[string]int // "METHOD /path" → requests still to answer 429
	refuse   map[string]int // "METHOD /path" → requests still to answer 422
	busy     map[string]int // "METHOD /path" → requests still to answer 409 lock_timeout
}

// Refuse makes the next n requests to a route (a `*` matches one path
// segment) answer 422 validation_failed, without running the handler: a
// create Orbit turns down, so the file can be fixed and sent again.
func (s *Server) Refuse(method, path string, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refuse == nil {
		s.refuse = map[string]int{}
	}
	s.refuse[method+" "+path] = n
}

// DropResponse makes the next n requests to a route commit and then lose
// their response: the handler runs, the connection closes without a word.
// It is the lost create response a resumed migration has to survive.
func (s *Server) DropResponse(method, path string, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drops == nil {
		s.drops = map[string]int{}
	}
	s.drops[method+" "+path] = n
}

// Throttle makes the next n requests to a route (a `*` matches one path
// segment) answer 429 with a
// Retry-After of zero seconds, without running the handler.
func (s *Server) Throttle(method, path string, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.throttle == nil {
		s.throttle = map[string]int{}
	}
	s.throttle[method+" "+path] = n
}

// Busy makes the next n requests to a route (a `*` matches one path
// segment) answer 409 lock_timeout, without running the handler: the row
// another transaction held past Orbit's lock wait.
func (s *Server) Busy(method, path string, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy == nil {
		s.busy = map[string]int{}
	}
	s.busy[method+" "+path] = n
}

// take decrements a per-route counter and reports whether it was positive.
func (s *Server) take(m map[string]int, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for pattern, n := range m {
		if ok, _ := pathpkg.Match(pattern, key); ok && n > 0 {
			m[pattern]--
			return true
		}
	}
	return false
}

// New starts a fake Orbit and stops it when the test ends.
func New(t testing.TB) *Server {
	s := &Server{APIVersion: orbitclient.SpecVersion, routes: map[string]http.HandlerFunc{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	s.Handle("GET", "/projects", func(w http.ResponseWriter, r *http.Request) {
		Reply(w, 200, map[string]any{"items": []map[string]any{{"id": ProjectID, "key": Project, "name": "procoder"}}, "nextCursor": ""})
	})
	s.Handle("GET", "/issue-types", func(w http.ResponseWriter, r *http.Request) {
		Reply(w, 200, map[string]any{"items": []map[string]any{
			{"id": "type-epic", "key": "epic", "name": "Epic", "hierarchyLevel": 0},
			{"id": "type-story", "key": "story", "name": "Story", "hierarchyLevel": 1},
			{"id": "type-bug", "key": "bug", "name": "Bug", "hierarchyLevel": 1},
			{"id": "type-task", "key": "task", "name": "Task", "hierarchyLevel": 1},
		}, "nextCursor": ""})
	})
	return s
}

// Handle routes method + path (after the organization prefix, e.g.
// "/issues" or "/issues/PROC-1/claims") to h, replacing any earlier route.
func (s *Server) Handle(method, path string, h http.HandlerFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routes[method+" "+path] = h
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := r.URL.Path
	if p, ok := strings.CutPrefix(path, "/api/v1/organizations/"+Org); ok {
		path = p
	} else {
		path = strings.TrimPrefix(path, "/api/v1")
	}
	s.mu.Lock()
	s.requests = append(s.requests, Request{Method: r.Method, Path: path, Query: r.URL.RawQuery,
		Header: r.Header.Clone(), Body: body})
	h, params := s.match(r.Method, path)
	s.mu.Unlock()
	for k, v := range params {
		r.SetPathValue(k, v)
	}
	if path == "/instance" && r.Method == "GET" && h == nil {
		Reply(w, 200, map[string]any{"apiVersion": s.APIVersion, "name": "fake"})
		return
	}
	if h == nil {
		Problem(w, 404, "not_found", "the fake has no route for "+r.Method+" "+path)
		return
	}
	r.Body = io.NopCloser(strings.NewReader(string(body)))
	if s.take(s.throttle, r.Method+" "+r.URL.Path) || s.take(s.throttle, r.Method+" "+path) {
		w.Header().Set("Retry-After", "0")
		Problem(w, 429, "rate_limited", "the fake's agent write limit")
		return
	}
	if s.take(s.busy, r.Method+" "+path) {
		Problem(w, 409, "lock_timeout", "Another change to the same object is in progress. Retry shortly.")
		return
	}
	if s.take(s.refuse, r.Method+" "+path) {
		Problem(w, 422, "validation_failed", "the fake turned this request down")
		return
	}
	if s.take(s.drops, r.Method+" "+path) {
		h(httptest.NewRecorder(), r)
		if hj, ok := w.(http.Hijacker); ok {
			if c, _, err := hj.Hijack(); err == nil {
				_ = c.Close()
			}
		}
		return
	}
	h(w, r)
}

// match finds the route for method and path. An exact route wins; a
// pattern segment written {name} matches any one segment, and its value is
// available to the handler as r.PathValue(name).
func (s *Server) match(method, path string) (http.HandlerFunc, map[string]string) {
	if h := s.routes[method+" "+path]; h != nil {
		return h, nil
	}
	got := strings.Split(path, "/")
	for key, h := range s.routes {
		m, pattern, _ := strings.Cut(key, " ")
		if m != method {
			continue
		}
		want := strings.Split(pattern, "/")
		if len(want) != len(got) {
			continue
		}
		params := map[string]string{}
		ok := true
		for i := range want {
			if strings.HasPrefix(want[i], "{") && strings.HasSuffix(want[i], "}") {
				params[want[i][1:len(want[i])-1]] = got[i]
				continue
			}
			if want[i] != got[i] {
				ok = false
				break
			}
		}
		if ok {
			return h, params
		}
	}
	return nil, nil
}

// Requests is every request received so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Sent is the requests matching method and path exactly.
func (s *Server) Sent(method, path string) []Request {
	var out []Request
	for _, r := range s.Requests() {
		if r.Method == method && r.Path == path {
			out = append(out, r)
		}
	}
	return out
}

// Writes is every request that is not a read (GET/HEAD).
func (s *Server) Writes() []Request {
	var out []Request
	for _, r := range s.Requests() {
		if r.Method != "GET" && r.Method != "HEAD" {
			out = append(out, r)
		}
	}
	return out
}

// Config is an Orbit-mode configuration pointing at this fake.
func (s *Server) Config() config.Config {
	return config.Config{BacklogBackend: "orbit", OrbitURL: s.URL, OrbitOrg: Org,
		OrbitProject: Project, OrbitBoard: Board}
}

// Env is the environment that binds the token to this fake.
func (s *Server) Env() func(string) string {
	return func(k string) string {
		switch k {
		case "PROCODER_ORBIT_TOKEN":
			return Token
		case "PROCODER_ORBIT_URL":
			return s.URL
		}
		return ""
	}
}

// Reply writes v as JSON with status.
func Reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Problem writes an RFC 9457 problem document with Orbit's code member.
func Problem(w http.ResponseWriter, status int, code, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "title": code, "status": status,
		"code": code, "detail": detail})
}
