package email

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// fakeClock advances only when the sender sleeps, so tests run instantly and
// can check exactly how long each send waited.
type fakeClock struct {
	t      time.Time
	sleeps []time.Duration
}

func (c *fakeClock) now() time.Time { return c.t }
func (c *fakeClock) sleep(_ context.Context, d time.Duration) error {
	c.sleeps = append(c.sleeps, d)
	if d > 0 {
		c.t = c.t.Add(d)
	}
	return nil
}

type scriptedSender struct {
	errs  []error
	calls int
}

func (s *scriptedSender) Send(context.Context, Message) error {
	s.calls++
	if len(s.errs) == 0 {
		return nil
	}
	err := s.errs[0]
	s.errs = s.errs[1:]
	return err
}

func newTestThrottled(next Sender, interval time.Duration) (*ThrottledSender, *fakeClock) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	s := NewThrottledSender(next, interval)
	s.now = clock.now
	s.sleep = clock.sleep
	return s, clock
}

func TestThrottledSender(t *testing.T) {
	t.Run("spaces consecutive sends by the interval", func(t *testing.T) {
		next := &scriptedSender{}
		s, clock := newTestThrottled(next, 200*time.Millisecond)
		start := clock.t

		for i := 0; i < 11; i++ {
			if err := s.Send(context.Background(), Message{}); err != nil {
				t.Fatalf("send %d: %v", i, err)
			}
		}

		if next.calls != 11 {
			t.Errorf("calls = %d, want 11", next.calls)
		}
		if got, want := clock.t.Sub(start), 10*200*time.Millisecond; got != want {
			t.Errorf("11 sends took %v, want %v", got, want)
		}
	})

	t.Run("does not wait when the last send was long ago", func(t *testing.T) {
		s, clock := newTestThrottled(&scriptedSender{}, 200*time.Millisecond)
		s.Send(context.Background(), Message{})
		clock.t = clock.t.Add(time.Hour)
		clock.sleeps = nil

		s.Send(context.Background(), Message{})

		if clock.sleeps[0] != 0 {
			t.Errorf("waited %v, want 0", clock.sleeps[0])
		}
	})

	t.Run("retries a rate-limited send after Retry-After", func(t *testing.T) {
		next := &scriptedSender{errs: []error{&RateLimitError{RetryAfter: 2 * time.Second}}}
		s, clock := newTestThrottled(next, 0)

		if err := s.Send(context.Background(), Message{}); err != nil {
			t.Fatalf("Send: %v", err)
		}
		if next.calls != 2 {
			t.Errorf("calls = %d, want 2", next.calls)
		}
		if !containsDuration(clock.sleeps, 2*time.Second) {
			t.Errorf("sleeps = %v, want one of 2s", clock.sleeps)
		}
	})

	t.Run("waits a default second when Retry-After is missing", func(t *testing.T) {
		next := &scriptedSender{errs: []error{&RateLimitError{}}}
		s, clock := newTestThrottled(next, 0)

		s.Send(context.Background(), Message{})

		if !containsDuration(clock.sleeps, time.Second) {
			t.Errorf("sleeps = %v, want one of 1s", clock.sleeps)
		}
	})

	t.Run("gives up after the retry limit", func(t *testing.T) {
		rl := &RateLimitError{RetryAfter: time.Second}
		next := &scriptedSender{errs: []error{rl, rl, rl, rl, rl}}
		s, _ := newTestThrottled(next, 0)

		err := s.Send(context.Background(), Message{})

		var got *RateLimitError
		if !errors.As(err, &got) {
			t.Fatalf("err = %v, want a RateLimitError", err)
		}
		if next.calls != 1+defaultRateLimitRetry {
			t.Errorf("calls = %d, want %d", next.calls, 1+defaultRateLimitRetry)
		}
	})

	t.Run("does not retry other errors", func(t *testing.T) {
		next := &scriptedSender{errs: []error{errors.New("invalid recipient")}}
		s, _ := newTestThrottled(next, 0)

		if err := s.Send(context.Background(), Message{}); err == nil {
			t.Fatal("expected an error")
		}
		if next.calls != 1 {
			t.Errorf("calls = %d, want 1", next.calls)
		}
	})

	t.Run("stops waiting when the context is cancelled", func(t *testing.T) {
		s := NewThrottledSender(&scriptedSender{}, time.Hour)
		s.Send(context.Background(), Message{})

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := s.Send(ctx, Message{}); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	})
}

func TestResendSenderRateLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"message":"Too many requests"}`))
	}))
	defer server.Close()

	sender := &ResendSender{apiKey: "k", from: "noreply@arkana.dev", baseURL: server.URL, httpClient: server.Client()}
	err := sender.Send(context.Background(), Message{To: "user@example.com"})

	var rl *RateLimitError
	if !errors.As(err, &rl) {
		t.Fatalf("err = %v, want a RateLimitError", err)
	}
	if rl.RetryAfter != time.Second {
		t.Errorf("RetryAfter = %v, want 1s", rl.RetryAfter)
	}
}

func containsDuration(ds []time.Duration, want time.Duration) bool {
	for _, d := range ds {
		if d == want {
			return true
		}
	}
	return false
}
