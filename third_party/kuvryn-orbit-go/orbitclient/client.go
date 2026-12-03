// Package orbitclient is the Go client for the Orbit REST API.
//
// types.go and operations.go are generated from api/openapi/orbit.yaml by
// tools/genclient (`go run ./tools/genclient`); CI fails while they are
// stale, as it does for the TypeScript client. Everything else in the package
// is hand-written: the transport, the bounded retry (retry.go), problem
// decoding (problem.go), cursor iteration (iterate.go) and the version
// handshake (compat.go).
//
// The client never logs, and a token is only ever sent in the Authorization
// header of a request to the base URL.
package orbitclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// maxResponseBytes bounds what the client reads of one response.
const maxResponseBytes = 64 << 20

// Operation describes one operation of the contract, by operationId.
type Operation struct {
	ID          string
	Method      string
	Path        string
	Permission  string // x-orbit-permission
	Idempotent  bool   // declares an Idempotency-Key header
	Conditional bool   // declares an If-Match header
	Request     string // media type of the request body, empty without one
}

// Lookup returns the operation with the given operationId.
func Lookup(id string) (Operation, bool) {
	op, ok := operationTable[id]
	return op, ok
}

// Operations lists every operation of the contract, sorted by operationId.
func Operations() []Operation {
	out := make([]Operation, 0, len(operationTable))
	for _, op := range operationTable {
		out = append(out, op)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// CallInput is what Call sends for an operation. The generated methods fill
// it from their typed parameters.
type CallInput struct {
	// Path holds the path parameters other than orgID, which the client fills.
	Path   map[string]string
	Query  url.Values
	Header http.Header
	// Body is encoded as JSON; json.RawMessage is sent as it is.
	Body any
}

// Response is a completed exchange: the last attempt's status, headers and
// body.
type Response struct {
	Status   int
	Header   http.Header
	Body     []byte
	Attempts int
	// Replayed is true when the server answered from an earlier request with
	// the same Idempotency-Key (Idempotent-Replayed: true).
	Replayed bool
	// ETag is the validator of the returned version, to send back in If-Match.
	ETag string
}

// Client calls one Orbit server as one principal in one organization.
type Client struct {
	base      string
	org       string
	token     string
	http      *http.Client
	userAgent string
	retry     RetryPolicy
	sleep     func(context.Context, time.Duration) error
	rand      func() float64
}

// Option configures New.
type Option func(*Client)

// WithToken sets the bearer token sent with every request.
func WithToken(token string) Option { return func(c *Client) { c.token = token } }

// WithHTTPClient replaces the HTTP client. Its redirect policy and timeout
// are then the caller's.
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// WithUserAgent sets the User-Agent header.
func WithUserAgent(ua string) Option { return func(c *Client) { c.userAgent = ua } }

// WithRetry sets the retry policy.
func WithRetry(p RetryPolicy) Option { return func(c *Client) { c.retry = p } }

// WithoutRetry sends every request once.
func WithoutRetry() Option { return func(c *Client) { c.retry = RetryPolicy{MaxAttempts: 1} } }

// WithSleeper replaces the wait between attempts; tests use it to run
// retries without waiting.
func WithSleeper(f func(context.Context, time.Duration) error) Option {
	return func(c *Client) { c.sleep = f }
}

// New returns a client for the server at baseURL (scheme and host, with an
// optional path prefix). org is the organization ID that fills {orgID} in
// tenant paths.
func New(baseURL, org string, opts ...Option) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("orbitclient: %q is not an http(s) base URL", baseURL)
	}
	c := &Client{
		base:      strings.TrimRight(u.String(), "/"),
		org:       org,
		userAgent: "orbit-client/" + SpecVersion,
		retry:     DefaultRetryPolicy(),
		sleep:     sleepContext,
		rand:      defaultRand,
	}
	for _, o := range opts {
		o(c)
	}
	if c.http == nil {
		c.http = &http.Client{
			Timeout: 60 * time.Second,
			// The API never redirects; following one could carry the token
			// to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	return c, nil
}

// BaseURL is the server URL the client calls.
func (c *Client) BaseURL() string { return c.base }

// Org is the organization the client acts in.
func (c *Client) Org() string { return c.org }

// Call performs an operation by operationId and returns the raw response. A
// non-2xx answer is returned together with a *Problem error.
func (c *Client) Call(ctx context.Context, id string, in CallInput) (*Response, error) {
	return c.call(ctx, id, in, nil)
}

// call is Call, decoding a 2xx JSON body into out when out is not nil.
func (c *Client) call(ctx context.Context, id string, in CallInput, out any) (*Response, error) {
	op, ok := operationTable[id]
	if !ok {
		return nil, fmt.Errorf("orbitclient: unknown operation %q", id)
	}
	path, err := fillPath(op.Path, c.org, in.Path)
	if err != nil {
		return nil, err
	}
	target := c.base + path
	if len(in.Query) > 0 {
		target += "?" + in.Query.Encode()
	}

	var body []byte
	if in.Body != nil {
		body, err = json.Marshal(in.Body)
		if err != nil {
			return nil, fmt.Errorf("orbitclient: encode %s request: %w", id, err)
		}
	}
	hdr := http.Header{}
	for k, v := range in.Header {
		hdr[http.CanonicalHeaderKey(k)] = v
	}
	if body != nil {
		ct := op.Request
		if ct == "" {
			ct = "application/json"
		}
		hdr.Set("Content-Type", ct)
	}

	resp, err := c.send(ctx, op.Method, target, hdr, body)
	if err != nil {
		return resp, err
	}
	if out != nil && len(resp.Body) > 0 {
		if err := json.Unmarshal(resp.Body, out); err != nil {
			return resp, fmt.Errorf("orbitclient: decode %s response: %w", id, err)
		}
	}
	return resp, nil
}

// fillPath substitutes {name} placeholders: orgID from the client, the rest
// from params.
func fillPath(tmpl, org string, params map[string]string) (string, error) {
	var b strings.Builder
	for {
		i := strings.IndexByte(tmpl, '{')
		if i < 0 {
			b.WriteString(tmpl)
			return b.String(), nil
		}
		j := strings.IndexByte(tmpl[i:], '}')
		if j < 0 {
			return "", fmt.Errorf("orbitclient: malformed path %q", tmpl)
		}
		name := tmpl[i+1 : i+j]
		val := params[name]
		if name == "orgID" {
			val = org
		}
		if val == "" {
			return "", fmt.Errorf("orbitclient: missing path parameter %s", name)
		}
		b.WriteString(tmpl[:i])
		b.WriteString(url.PathEscape(val))
		tmpl = tmpl[i+j+1:]
	}
}

// send performs a request with the retry policy.
func (c *Client) send(ctx context.Context, method, target string, hdr http.Header, body []byte) (*Response, error) {
	retryable := method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions || hdr.Get("Idempotency-Key") != ""
	attempts := c.retry.MaxAttempts
	if attempts < 1 {
		attempts = 1
	}
	var waited time.Duration
	for attempt := 1; ; attempt++ {
		resp, err := c.once(ctx, method, target, hdr, body)
		if resp != nil {
			resp.Attempts = attempt
		}
		if err == nil {
			return resp, nil
		}
		if ctx.Err() != nil {
			return resp, ctx.Err()
		}
		var wait time.Duration
		again := false
		var p *Problem
		var nerr *NetworkError
		switch {
		case errors.As(err, &p):
			again = retryable && (p.Status == http.StatusTooManyRequests || p.Status == http.StatusServiceUnavailable)
			wait = p.RetryAfter
		case errors.As(err, &nerr):
			again = retryable
		}
		if !again || attempt >= attempts {
			return resp, err
		}
		if wait <= 0 {
			wait = c.retry.backoff(attempt, c.rand)
		}
		if c.retry.MaxWait > 0 && waited+wait > c.retry.MaxWait {
			return resp, err
		}
		if err := c.sleep(ctx, wait); err != nil {
			return resp, err
		}
		waited += wait
	}
}

// once performs one attempt. A 4xx or 5xx answer is a *Problem; a transport
// failure is a *NetworkError.
func (c *Client) once(ctx context.Context, method, target string, hdr http.Header, body []byte) (*Response, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, fmt.Errorf("orbitclient: build request: %w", err)
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	req.Header.Set("Accept", "application/json, application/problem+json")
	req.Header.Set("User-Agent", c.userAgent)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, &NetworkError{Op: method, Err: err}
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes))
	if err != nil {
		return nil, &NetworkError{Op: method, Err: err}
	}
	resp := &Response{
		Status: res.StatusCode, Header: res.Header, Body: raw,
		Replayed: res.Header.Get("Idempotent-Replayed") == "true",
		ETag:     res.Header.Get("ETag"),
	}
	if res.StatusCode >= 400 {
		return resp, decodeProblem(res.StatusCode, raw, res.Header)
	}
	return resp, nil
}

// pathValue renders a path parameter.
func pathValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

// scalars renders a parameter value as the strings that go on the wire; none
// for an absent optional value.
func scalars(v any) []string {
	switch x := v.(type) {
	case string:
		if x != "" {
			return []string{x}
		}
	case *string:
		if x != nil {
			return []string{*x}
		}
	case int64:
		return []string{strconv.FormatInt(x, 10)}
	case *int64:
		if x != nil {
			return []string{strconv.FormatInt(*x, 10)}
		}
	case float64:
		return []string{strconv.FormatFloat(x, 'f', -1, 64)}
	case *float64:
		if x != nil {
			return []string{strconv.FormatFloat(*x, 'f', -1, 64)}
		}
	case bool:
		return []string{strconv.FormatBool(x)}
	case *bool:
		if x != nil {
			return []string{strconv.FormatBool(*x)}
		}
	case []string:
		return x
	}
	return nil
}

func setQuery(q url.Values, name string, v any) {
	for _, s := range scalars(v) {
		q.Add(name, s)
	}
}

func setHeader(h http.Header, name string, v any) {
	if vals := scalars(v); len(vals) > 0 {
		h.Set(name, vals[0])
	}
}
