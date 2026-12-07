package email

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Resend allows 10 requests per second for this account. Sending at half
// that leaves headroom for any other traffic on the same API key.
const (
	DefaultSendInterval   = 200 * time.Millisecond
	defaultRateLimitRetry = 3
	defaultRetryWait      = time.Second
)

// ThrottledSender wraps a Sender so sends are spaced at least interval apart,
// across every caller (a broadcast and a signup's confirmation email share the
// same budget). If the provider still answers with a rate limit, the send
// waits and is retried a few times before the error is returned.
type ThrottledSender struct {
	next       Sender
	interval   time.Duration
	maxRetries int

	mu       sync.Mutex
	nextSlot time.Time

	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
}

// NewThrottledSender wraps next so it sends at most once per interval.
func NewThrottledSender(next Sender, interval time.Duration) *ThrottledSender {
	return &ThrottledSender{
		next:       next,
		interval:   interval,
		maxRetries: defaultRateLimitRetry,
		now:        time.Now,
		sleep:      sleepCtx,
	}
}

func (s *ThrottledSender) Send(ctx context.Context, msg Message) error {
	for attempt := 0; ; attempt++ {
		if err := s.waitForSlot(ctx); err != nil {
			return err
		}
		err := s.next.Send(ctx, msg)

		var rateErr *RateLimitError
		if !errors.As(err, &rateErr) || attempt >= s.maxRetries {
			return err
		}
		wait := rateErr.RetryAfter
		if wait <= 0 {
			wait = defaultRetryWait
		}
		if err := s.sleep(ctx, wait); err != nil {
			return err
		}
	}
}

// waitForSlot reserves the next free send time and waits until it arrives.
// Reserving under the lock and waiting outside it keeps concurrent callers in
// order without holding the lock while asleep.
func (s *ThrottledSender) waitForSlot(ctx context.Context) error {
	s.mu.Lock()
	now := s.now()
	slot := s.nextSlot
	if slot.Before(now) {
		slot = now
	}
	s.nextSlot = slot.Add(s.interval)
	s.mu.Unlock()

	return s.sleep(ctx, slot.Sub(now))
}

func sleepCtx(ctx context.Context, d time.Duration) error {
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
