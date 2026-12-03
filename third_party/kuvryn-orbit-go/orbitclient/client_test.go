package orbitclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func init() {
	operationTable["testGet"] = Operation{ID: "testGet", Method: "GET", Path: "/t/{orgID}/x/{itemID}"}
	operationTable["testPost"] = Operation{ID: "testPost", Method: "POST", Path: "/t/{orgID}/x", Idempotent: true, Request: "application/json"}
}

// script answers each request with the next status; the last repeats.
type script struct {
	mu       sync.Mutex
	statuses []int
	headers  map[string]string
	seen     []*http.Request
	keys     []string
}

func (s *script) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	n := len(s.seen)
	s.seen = append(s.seen, r)
	s.keys = append(s.keys, r.Header.Get("Idempotency-Key"))
	st := s.statuses[len(s.statuses)-1]
	if n < len(s.statuses) {
		st = s.statuses[n]
	}
	s.mu.Unlock()
	for k, v := range s.headers {
		w.Header().Set(k, v)
	}
	if st >= 400 {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(st)
		_, _ = fmt.Fprintf(w, `{"type":"about:blank","title":"nope","status":%d,"code":"some_code"}`, st)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(st)
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (s *script) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.seen)
}

// newTestClient returns a client whose waits are recorded, not slept.
func newTestClient(t *testing.T, url string, opts ...Option) (*Client, *[]time.Duration) {
	t.Helper()
	var waits []time.Duration
	opts = append([]Option{
		WithToken("orb_agt_secret-token-value"),
		WithSleeper(func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }),
	}, opts...)
	c, err := New(url, "org-1", opts...)
	if err != nil {
		t.Fatal(err)
	}
	c.rand = func() float64 { return 0.5 }
	return c, &waits
}

func get(c *Client) (*Response, error) {
	return c.Call(context.Background(), "testGet", CallInput{Path: map[string]string{"itemID": "7"}})
}

func post(c *Client, key string) (*Response, error) {
	in := CallInput{Body: map[string]string{"a": "b"}, Header: http.Header{}}
	if key != "" {
		in.Header.Set("Idempotency-Key", key)
	}
	return c.Call(context.Background(), "testPost", in)
}

// TestRetryRules catches the retry policy of ORB-1001 drifting: what is
// retried (GETs and keyed mutations, on 429, 503 and network failures), what
// never is (a mutation without a key, 409, 412, 422), and the 3 attempts.
func TestRetryRules(t *testing.T) {
	tests := []struct {
		name     string
		statuses []int
		do       func(*Client) (*Response, error)
		attempts int
		wantCode int // 0 = success
	}{
		{"GET 503 then ok", []int{503, 503, 200}, get, 3, 0},
		{"GET 503 forever stops at 3 attempts", []int{503}, get, 3, 503},
		{"GET 429 then ok", []int{429, 200}, get, 2, 0},
		{"POST without a key is never retried", []int{503, 200}, func(c *Client) (*Response, error) { return post(c, "") }, 1, 503},
		{"POST with a key is retried", []int{429, 200}, func(c *Client) (*Response, error) { return post(c, "k-1") }, 2, 0},
		{"GET 409 is not retried", []int{409, 200}, get, 1, 409},
		{"GET 412 is not retried", []int{412, 200}, get, 1, 412},
		{"GET 422 is not retried", []int{422, 200}, get, 1, 422},
		{"GET 500 is not retried", []int{500, 200}, get, 1, 500},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := &script{statuses: tc.statuses}
			srv := httptest.NewServer(s)
			defer srv.Close()
			c, _ := newTestClient(t, srv.URL)
			resp, err := tc.do(c)
			if got := s.count(); got != tc.attempts {
				t.Errorf("%d requests, want %d", got, tc.attempts)
			}
			if tc.wantCode == 0 {
				if err != nil {
					t.Fatalf("unexpected error %v", err)
				}
				return
			}
			var p *Problem
			if !errors.As(err, &p) || p.Status != tc.wantCode || p.Code != "some_code" {
				t.Fatalf("error %v, want a %d problem with its code", err, tc.wantCode)
			}
			if resp == nil || resp.Attempts != tc.attempts {
				t.Errorf("response %+v, want Attempts %d", resp, tc.attempts)
			}
		})
	}
}

// TestRetryReusesTheIdempotencyKey catches a retry minting a fresh key,
// which would let the server run the mutation twice.
func TestRetryReusesTheIdempotencyKey(t *testing.T) {
	s := &script{statuses: []int{503, 503, 201}}
	srv := httptest.NewServer(s)
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	if _, err := post(c, "key-123"); err != nil {
		t.Fatal(err)
	}
	for i, k := range s.keys {
		if k != "key-123" {
			t.Errorf("attempt %d sent Idempotency-Key %q", i+1, k)
		}
	}
}

// TestRetryAfter catches Retry-After being ignored or exceeding the 30 s
// budget: the wait is the header's, and a wait past the budget ends the
// retries instead of sleeping.
func TestRetryAfter(t *testing.T) {
	s := &script{statuses: []int{429, 200}, headers: map[string]string{"Retry-After": "2"}}
	srv := httptest.NewServer(s)
	defer srv.Close()
	c, waits := newTestClient(t, srv.URL)
	if _, err := get(c); err != nil {
		t.Fatal(err)
	}
	if len(*waits) != 1 || (*waits)[0] != 2*time.Second {
		t.Errorf("waited %v, want one 2s wait", *waits)
	}

	s = &script{statuses: []int{429, 200}, headers: map[string]string{"Retry-After": "40"}}
	srv2 := httptest.NewServer(s)
	defer srv2.Close()
	c, waits = newTestClient(t, srv2.URL)
	_, err := get(c)
	var p *Problem
	if !errors.As(err, &p) || p.Status != 429 || p.RetryAfter != 40*time.Second {
		t.Fatalf("error %v, want the 429 with its Retry-After", err)
	}
	if s.count() != 1 || len(*waits) != 0 {
		t.Errorf("%d requests, waits %v: a wait over the 30s budget must not be taken", s.count(), *waits)
	}
}

// TestBackoffIsBoundedAndJittered catches the backoff growing past its cap or
// ignoring the jitter source.
func TestBackoffIsBoundedAndJittered(t *testing.T) {
	p := DefaultRetryPolicy()
	if got := p.backoff(1, func() float64 { return 1 }); got != 500*time.Millisecond {
		t.Errorf("first backoff at full jitter = %v", got)
	}
	if got := p.backoff(3, func() float64 { return 1 }); got != 2*time.Second {
		t.Errorf("third backoff at full jitter = %v", got)
	}
	if got := p.backoff(30, func() float64 { return 1 }); got != 8*time.Second {
		t.Errorf("backoff must stop at MaxDelay, got %v", got)
	}
	if got := p.backoff(2, func() float64 { return 0 }); got != 0 {
		t.Errorf("zero jitter = %v, want 0", got)
	}
}

// TestNetworkFailure catches a refused connection not being retried and
// reported as a NetworkError.
func TestNetworkFailure(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	c, waits := newTestClient(t, url)
	_, err := get(c)
	var ne *NetworkError
	if !errors.As(err, &ne) {
		t.Fatalf("error %T %v, want *NetworkError", err, err)
	}
	if len(*waits) != 2 {
		t.Errorf("waited %d times, want 2 (three attempts)", len(*waits))
	}
	if strings.Contains(err.Error(), "secret-token-value") {
		t.Error("the error text carries the token")
	}
}

// TestCancelStopsRetrying catches a cancelled context being retried.
func TestCancelStopsRetrying(t *testing.T) {
	s := &script{statuses: []int{503}}
	srv := httptest.NewServer(s)
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL, WithSleeper(func(ctx context.Context, _ time.Duration) error { return context.Canceled }))
	_, err := get(c)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v, want context.Canceled", err)
	}
}

// TestWithoutRetry catches WithoutRetry still retrying.
func TestWithoutRetry(t *testing.T) {
	s := &script{statuses: []int{503, 200}}
	srv := httptest.NewServer(s)
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL, WithoutRetry())
	if _, err := get(c); err == nil || s.count() != 1 {
		t.Fatalf("err %v after %d requests, want one failed request", err, s.count())
	}
}

// TestRequestShape catches the wire format: the organization and path
// parameters in the URL (escaped), the bearer header, the JSON body and its
// media type.
func TestRequestShape(t *testing.T) {
	var got *http.Request
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		body = make([]byte, 64)
		n, _ := r.Body.Read(body)
		body = body[:n]
		w.Header().Set("ETag", `"v3"`)
		w.Header().Set("Idempotent-Replayed", "true")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL+"/", WithUserAgent("orbit-cli/9.9.9"))

	resp, err := c.Call(context.Background(), "testGet", CallInput{Path: map[string]string{"itemID": "a/b c"}})
	if err != nil {
		t.Fatal(err)
	}
	if got.URL.EscapedPath() != "/t/org-1/x/a%2Fb%20c" {
		t.Errorf("path %q", got.URL.EscapedPath())
	}
	if got.Header.Get("Authorization") != "Bearer orb_agt_secret-token-value" || got.Header.Get("User-Agent") != "orbit-cli/9.9.9" {
		t.Errorf("headers %v", got.Header)
	}
	if resp.ETag != `"v3"` || !resp.Replayed {
		t.Errorf("response %+v lacks the ETag or the replay marker", resp)
	}

	if _, err := post(c, "k"); err != nil {
		t.Fatal(err)
	}
	if got.Header.Get("Content-Type") != "application/json" || string(body) != `{"a":"b"}` {
		t.Errorf("content type %q, body %q", got.Header.Get("Content-Type"), body)
	}
}

// TestMissingPathParameter catches a request going out with an unfilled path.
func TestMissingPathParameter(t *testing.T) {
	c, _ := newTestClient(t, "http://127.0.0.1:1")
	if _, err := c.Call(context.Background(), "testGet", CallInput{}); err == nil || !strings.Contains(err.Error(), "itemID") {
		t.Fatalf("error %v, want the missing itemID named", err)
	}
	if _, err := c.Call(context.Background(), "noSuchOperation", CallInput{}); err == nil {
		t.Fatal("an unknown operation was accepted")
	}
}

// TestNewRejectsBadBaseURL catches a base URL without scheme or host.
func TestNewRejectsBadBaseURL(t *testing.T) {
	for _, u := range []string{"", "orbit.example.com", "ftp://x", "http://"} {
		if _, err := New(u, "o"); err == nil {
			t.Errorf("New(%q) succeeded", u)
		}
	}
}

// TestProblemDecoding catches the problem document being flattened: the
// standard members land in fields, every other member in Extensions, and a
// body that is not a problem still yields a status-only Problem.
func TestProblemDecoding(t *testing.T) {
	p := decodeProblem(409, []byte(`{"type":"about:blank","title":"Stale","status":409,"code":"stale_fence","detail":"fence 3","requestId":"r-1","retryable":false,"claimState":"expired"}`), http.Header{"Retry-After": {"3"}})
	if p.Code != "stale_fence" || p.Detail != "fence 3" || p.RequestID != "r-1" || p.RetryAfter != 3*time.Second {
		t.Errorf("problem %+v", p)
	}
	if string(p.Extensions["claimState"]) != `"expired"` {
		t.Errorf("extensions %v", p.Extensions)
	}
	var round map[string]any
	if err := json.Unmarshal(p.Raw, &round); err != nil || round["code"] != "stale_fence" {
		t.Errorf("raw %s: %v", p.Raw, err)
	}
	html := decodeProblem(502, []byte("<html>bad gateway</html>"), http.Header{})
	if html.Status != 502 || html.Title != "Bad Gateway" || html.Raw != nil {
		t.Errorf("non-problem body gave %+v", html)
	}
}

// TestParseRetryAfter catches the two Retry-After forms.
func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if d := parseRetryAfter("5", now); d != 5*time.Second {
		t.Errorf("seconds = %v", d)
	}
	if d := parseRetryAfter(now.Add(7*time.Second).UTC().Format(http.TimeFormat), now); d != 7*time.Second {
		t.Errorf("date = %v", d)
	}
	for _, bad := range []string{"", "-3", "soon"} {
		if d := parseRetryAfter(bad, now); d != 0 {
			t.Errorf("%q = %v", bad, d)
		}
	}
}

// TestCompare catches the version handshake: an older CLI than the server's
// minimum and another major API version are refused, a newer server minor
// only warns, and a server that says nothing is accepted.
func TestCompare(t *testing.T) {
	tests := []struct {
		name                     string
		cli, client, server, min string
		incompatible, warns      bool
	}{
		{"same", "1.2.0", "1.2.0", "1.2.0", "1.0.0", false, false},
		{"cli below minimum", "1.0.0", "1.2.0", "1.2.0", "1.1.0", true, false},
		{"cli equal to minimum", "1.1.0", "1.2.0", "1.2.0", "1.1.0", false, false},
		{"server major differs", "1.2.0", "1.2.0", "2.0.0", "", true, false},
		{"server minor newer", "1.2.0", "1.2.0", "1.3.0", "", false, true},
		{"server minor older", "1.2.0", "1.2.0", "1.1.0", "", false, false},
		{"server patch newer", "1.2.0", "1.2.0", "1.2.9", "", false, false},
		{"server says nothing", "1.2.0", "1.2.0", "", "", false, false},
		{"dev cli skips the minimum", "dev", "1.2.0", "1.2.0", "9.0.0", false, false},
		{"pre-release suffix ignored", "1.2.0-rc1", "1.2.0", "1.2.0", "1.2.0", false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Compare(tc.cli, tc.client, tc.server, tc.min)
			var inc *IncompatibleError
			if got := errors.As(err, &inc); got != tc.incompatible {
				t.Fatalf("incompatible = %v (%v), want %v", got, err, tc.incompatible)
			}
			if (c.Warning != "") != tc.warns {
				t.Errorf("warning %q, want warning = %v", c.Warning, tc.warns)
			}
		})
	}
}

// TestIterate catches pagination dropping a page, looping on a repeated
// cursor, or ignoring a yield error.
func TestIterate(t *testing.T) {
	pages := map[string]string{
		"":  `{"items":[1,2],"nextCursor":"a"}`,
		"a": `{"items":[3],"nextCursor":"b"}`,
		"b": `{"items":[4],"nextCursor":null}`,
		"x": `{"items":[9],"nextCursor":"x"}`,
	}
	fetch := func(_ context.Context, cursor string) (*Response, error) {
		return &Response{Body: []byte(pages[cursor])}, nil
	}
	var got []string
	err := Iterate(context.Background(), fetch, func(it json.RawMessage) error { got = append(got, string(it)); return nil })
	if err != nil || strings.Join(got, ",") != "1,2,3,4" {
		t.Fatalf("items %v, err %v", got, err)
	}

	loop := func(_ context.Context, cursor string) (*Response, error) {
		return &Response{Body: []byte(`{"items":[9],"nextCursor":"x"}`)}, nil
	}
	n := 0
	if err := Iterate(context.Background(), loop, func(json.RawMessage) error { n++; return nil }); err != nil || n != 2 {
		t.Errorf("repeating cursor: %d items, err %v; want to stop after the repeat", n, err)
	}

	stop := errors.New("enough")
	if err := Iterate(context.Background(), fetch, func(json.RawMessage) error { return stop }); !errors.Is(err, stop) {
		t.Errorf("yield error not returned: %v", err)
	}
}
