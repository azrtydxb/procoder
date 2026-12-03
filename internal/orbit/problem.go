package orbit

import (
	"context"
	"errors"
	"net"
	"regexp"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"
)

// tokenRe is anything shaped like an Orbit credential. Redact runs it over
// every sentence this package hands out, whatever produced it.
var tokenRe = regexp.MustCompile(`orb_[a-z]+_[A-Za-z0-9_\-]+`)

// Redact removes anything shaped like an Orbit token from s.
func Redact(s string) string { return tokenRe.ReplaceAllString(s, "<redacted>") }

// Describe is the one sentence a refusal or a NOT checked line carries.
// An unreachable Orbit reads "not checked", never as an empty answer.
func Describe(err error) string {
	var p *orbitclient.Problem
	var ne *orbitclient.NetworkError
	var nerr net.Error
	switch {
	case err == nil:
		return ""
	case errors.As(err, &p):
		if p.Status == 401 || p.Status == 403 {
			return Redact("Orbit refused the credential: " + nonEmpty(p.Code, p.Title))
		}
		msg := "Orbit refused: " + nonEmpty(p.Code, p.Title)
		if p.Detail != "" {
			msg += " — " + p.Detail
		}
		return Redact(msg)
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &nerr) && nerr.Timeout():
		return "Orbit: not checked (timeout)"
	case errors.As(err, &ne):
		return Redact("Orbit: not checked (" + ne.Err.Error() + ")")
	}
	return Redact("Orbit: " + err.Error())
}

// Code is the problem code of an Orbit refusal, "" for anything else.
func Code(err error) string {
	var p *orbitclient.Problem
	if errors.As(err, &p) {
		return p.Code
	}
	return ""
}

// Unreachable reports whether err means Orbit was never answered — a
// network failure or a timeout, where a write may or may not have landed.
func Unreachable(err error) bool {
	var ne *orbitclient.NetworkError
	var nerr net.Error
	return errors.As(err, &ne) || errors.Is(err, context.DeadlineExceeded) ||
		(errors.As(err, &nerr) && nerr.Timeout())
}

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
