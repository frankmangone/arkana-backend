package email

import (
	"context"
	"errors"
)

// ErrNotConfigured means email cannot be sent or its links signed because the
// server was started without the settings it needs.
var ErrNotConfigured = errors.New("email is not configured")

// Message is a provider-agnostic single email to send.
type Message struct {
	To       string
	Subject  string
	HTMLBody string
	// TextBody is the plain-text alternative, for mail clients that do not
	// show HTML and as a signal of legitimate mail to spam filters.
	TextBody string
	// Headers are extra email headers, such as List-Unsubscribe.
	Headers map[string]string
}

// Sender sends a single email. Implementations wrap a specific provider
// (e.g. Resend); swapping providers means writing a new Sender, not
// changing any of its callers.
type Sender interface {
	Send(ctx context.Context, msg Message) error
}

// UnconfiguredSender stands in for a real Sender when the provider settings
// are missing: every send fails with ErrNotConfigured, so the server can start
// and the failure is clear, instead of a request to the provider that cannot
// succeed.
type UnconfiguredSender struct{}

func (UnconfiguredSender) Send(context.Context, Message) error {
	return ErrNotConfigured
}
