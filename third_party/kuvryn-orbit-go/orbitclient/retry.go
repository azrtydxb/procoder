package orbitclient

import (
	"context"
	"math/rand/v2"
	"time"
)

// RetryPolicy bounds the client's retries.
//
// A request is retried only when it is a GET, HEAD or OPTIONS, or carries an
// Idempotency-Key, and only after a network failure, a 429 or a 503. A 4xx
// other than 429 is never retried. A Retry-After header sets the wait;
// otherwise the wait is exponential backoff with full jitter. The retries
// stop when the total wait would pass MaxWait.
type RetryPolicy struct {
	// MaxAttempts is the number of attempts including the first.
	MaxAttempts int
	// MaxWait bounds the total time spent waiting between attempts.
	MaxWait time.Duration
	// BaseDelay and MaxDelay shape the backoff: attempt n waits a random
	// time up to min(MaxDelay, BaseDelay * 2^(n-1)).
	BaseDelay time.Duration
	MaxDelay  time.Duration
}

// DefaultRetryPolicy is three attempts within 30 seconds of waiting.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{MaxAttempts: 3, MaxWait: 30 * time.Second, BaseDelay: 500 * time.Millisecond, MaxDelay: 8 * time.Second}
}

// backoff is the wait before the attempt after attempt n (1-based).
func (p RetryPolicy) backoff(n int, rnd func() float64) time.Duration {
	base, limit := p.BaseDelay, p.MaxDelay
	if base <= 0 {
		return 0
	}
	d := base
	for i := 1; i < n && (limit <= 0 || d < limit); i++ {
		d *= 2
	}
	if limit > 0 && d > limit {
		d = limit
	}
	return time.Duration(rnd() * float64(d))
}

func defaultRand() float64 { return rand.Float64() } // #nosec G404 -- backoff jitter, not a secret

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
