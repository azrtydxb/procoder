package orbitclient

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Problem is an RFC 9457 problem document answered with a 4xx or 5xx status
// (ADR 0003). Code is Orbit's stable machine code, such as
// precondition_failed or stale_fence.
type Problem struct {
	Status    int
	Type      string
	Title     string
	Code      string
	Detail    string
	Instance  string
	RequestID string
	Retryable bool
	// Extensions holds every member the fields above do not name, such as
	// errors, position or reasons.
	Extensions map[string]json.RawMessage
	// Raw is the document as received, empty when the body was not a problem
	// document.
	Raw json.RawMessage
	// RetryAfter is the Retry-After header, zero when absent.
	RetryAfter time.Duration
}

// Error never includes anything but the status and the document's own words.
func (p *Problem) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "orbit: %d", p.Status)
	if p.Code != "" {
		b.WriteString(" " + p.Code)
	}
	if p.Title != "" {
		b.WriteString(": " + p.Title)
	}
	if p.Detail != "" {
		b.WriteString(": " + p.Detail)
	}
	return b.String()
}

// NetworkError is a transport failure: no answer was received.
type NetworkError struct {
	Op  string
	Err error
}

func (e *NetworkError) Error() string {
	return "orbit: network error on " + e.Op + ": " + e.Err.Error()
}

func (e *NetworkError) Unwrap() error { return e.Err }

var knownProblemMembers = map[string]bool{
	"type": true, "title": true, "status": true, "code": true, "detail": true,
	"instance": true, "requestId": true, "retryable": true,
}

func decodeProblem(status int, body []byte, h http.Header) *Problem {
	p := &Problem{Status: status, RetryAfter: parseRetryAfter(h.Get("Retry-After"), time.Now())}
	var members map[string]json.RawMessage
	if json.Unmarshal(body, &members) != nil || members == nil {
		p.Title = http.StatusText(status)
		return p
	}
	p.Raw = append(json.RawMessage(nil), body...)
	str := func(k string) string {
		var s string
		_ = json.Unmarshal(members[k], &s)
		return s
	}
	p.Type, p.Title, p.Code = str("type"), str("title"), str("code")
	p.Detail, p.Instance, p.RequestID = str("detail"), str("instance"), str("requestId")
	_ = json.Unmarshal(members["retryable"], &p.Retryable)
	if p.Title == "" {
		p.Title = http.StatusText(status)
	}
	for k, v := range members {
		if !knownProblemMembers[k] {
			if p.Extensions == nil {
				p.Extensions = map[string]json.RawMessage{}
			}
			p.Extensions[k] = v
		}
	}
	return p
}

// parseRetryAfter reads delay-seconds or an HTTP date.
func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil {
		if n < 0 {
			return 0
		}
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := t.Sub(now); d > 0 {
			return d
		}
	}
	return 0
}
