package email

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"strconv"
	"time"
)

const resendBaseURL = "https://api.resend.com"

// ResendSender sends email through Resend's REST API.
type ResendSender struct {
	apiKey     string
	from       string
	baseURL    string
	httpClient *http.Client
}

// senderName is shown as the sender when the configured address has no name of
// its own, so mail arrives from "Arkana" rather than from "noreply".
const senderName = "Arkana"

// displayFrom gives a bare address the sender's name. An address that already
// has one, or that is not an address at all, is left as configured.
func displayFrom(from string) string {
	addr, err := mail.ParseAddress(from)
	if err != nil {
		return from
	}
	if addr.Name == "" {
		addr.Name = senderName
	}
	return addr.String()
}

// NewResendSender creates a Sender backed by Resend. from is the sending
// address, optionally with a display name ("Arkana <noreply@arkana.blog>").
func NewResendSender(apiKey, from string) *ResendSender {
	return &ResendSender{
		apiKey:     apiKey,
		from:       displayFrom(from),
		baseURL:    resendBaseURL,
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}
}

func (s *ResendSender) Send(ctx context.Context, msg Message) error {
	fields := map[string]any{
		"from":    s.from,
		"to":      msg.To,
		"subject": msg.Subject,
		"html":    msg.HTMLBody,
	}
	if msg.TextBody != "" {
		fields["text"] = msg.TextBody
	}
	if len(msg.Headers) > 0 {
		fields["headers"] = msg.Headers
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("failed to encode email payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/emails", bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.apiKey)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send email: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-side close, nothing actionable on failure

	if resp.StatusCode == http.StatusTooManyRequests {
		body, _ := io.ReadAll(resp.Body)
		return &RateLimitError{RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After")), Body: string(body)}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("resend: unexpected status %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// RateLimitError means Resend refused a send because too many requests came
// too quickly. RetryAfter is how long Resend asked us to wait, or zero if it
// did not say.
type RateLimitError struct {
	RetryAfter time.Duration
	Body       string
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("resend: unexpected status %d: %s", http.StatusTooManyRequests, e.Body)
}

// parseRetryAfter reads a Retry-After header given in seconds. Anything else,
// including the HTTP-date form Resend does not use, counts as not given.
func parseRetryAfter(v string) time.Duration {
	secs, err := strconv.ParseFloat(v, 64)
	if err != nil || secs < 0 {
		return 0
	}
	return time.Duration(secs * float64(time.Second))
}
