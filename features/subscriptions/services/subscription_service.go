// Package services implements the subscription business logic: guest and
// authenticated signup, email confirmation, unsubscribe (both the logged-in
// and token-based one-click paths), status lookups, and broadcasting new-post
// notifications. The main type is SubscriptionService, constructed via
// NewSubscriptionService and wired with a *sql.DB, an email.Sender, and the
// token secret / frontend URL used to sign and build the links embedded in
// outgoing emails. It persists through queries.SubscriptionQueries and
// renders outgoing email bodies using the templates in this package.
package services

import (
	postservices "arkana/features/posts/services"
	"arkana/features/subscriptions/models"
	"arkana/features/subscriptions/queries"
	"arkana/shared/email"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
)

var (
	ErrInvalidToken = errors.New("invalid token")
	ErrPostNotFound = errors.New("post not found")
)

// BroadcastResult counts what a broadcast did: emails sent, ones that failed
// (a rerun retries them), and subscribers skipped because an earlier run
// already reached them.
type BroadcastResult struct {
	Sent    int
	Failed  int
	Skipped int
}

type SubscriptionService struct {
	db          *sql.DB
	queries     queries.SubscriptionQueries
	sender      email.Sender
	tokenSecret string
	frontendURL string
}

// NewSubscriptionService constructs a SubscriptionService backed by db, using
// sender to deliver confirmation and broadcast emails, tokenSecret to sign
// and verify subscription tokens, and frontendURL to build the links
// embedded in those emails.
func NewSubscriptionService(db *sql.DB, sender email.Sender, tokenSecret, frontendURL string) *SubscriptionService {
	return &SubscriptionService{
		db:          db,
		queries:     queries.NewSQLSubscriptionQueries(db),
		sender:      sender,
		tokenSecret: tokenSecret,
		frontendURL: frontendURL,
	}
}

// Subscribe handles a guest signup. It always returns nil (success) unless
// an internal error occurs — including when the email belongs to an
// existing user account, which is silently rejected (logged, no row
// created, no email sent) so the response never discloses whether an
// email is registered.
func (s *SubscriptionService) Subscribe(ctx context.Context, emailAddr string) error {
	if err := s.ensureConfigured(); err != nil {
		return err
	}
	exists, err := s.queries.UserEmailExists(emailAddr)
	if err != nil {
		return err
	}
	if exists {
		log.Printf("subscribe: rejected a guest signup matching an existing account")
		return nil
	}

	id, status, err := s.queries.GetSubscriberByEmail(emailAddr)
	switch {
	case err == nil:
		if status == models.StatusConfirmed {
			return nil
		}
		if err := s.queries.UpdateSubscriberStatus(id, models.StatusPending); err != nil {
			return err
		}
	case errors.Is(err, sql.ErrNoRows):
		newID, err := s.queries.InsertSubscriber(emailAddr, models.StatusPending)
		if err != nil {
			return err
		}
		id = int(newID)
	default:
		return err
	}

	return s.sendConfirmEmail(ctx, id, emailAddr)
}

// ConfirmSubscription confirms a pending subscriber. It's idempotent.
func (s *SubscriptionService) ConfirmSubscription(ctx context.Context, subscriberID int, token string) error {
	if err := s.ensureConfigured(); err != nil {
		return err
	}
	if !VerifySubscriptionToken(s.tokenSecret, subscriberID, PurposeConfirm, token) {
		return ErrInvalidToken
	}
	return s.queries.ConfirmSubscriber(subscriberID)
}

// AuthenticatedSubscribe subscribes a logged-in user immediately as
// confirmed. If a guest row already exists for their account email, it
// links and confirms that row instead of creating a duplicate.
func (s *SubscriptionService) AuthenticatedSubscribe(ctx context.Context, userID int, userEmail string) error {
	id, err := s.queries.GetSubscriberIDByEmail(userEmail)
	switch {
	case err == nil:
		return s.queries.LinkAndConfirmSubscriber(userID, id)
	case errors.Is(err, sql.ErrNoRows):
		return s.queries.InsertConfirmedSubscriber(userID, userEmail)
	default:
		return err
	}
}

// AuthenticatedUnsubscribe unsubscribes the logged-in user's row. A no-op
// (no error) if they were never subscribed.
func (s *SubscriptionService) AuthenticatedUnsubscribe(ctx context.Context, userID int) error {
	return s.queries.UnsubscribeByUserID(userID)
}

// UnsubscribeByToken is the public, no-login one-click unsubscribe path.
func (s *SubscriptionService) UnsubscribeByToken(ctx context.Context, subscriberID int, token string) error {
	if err := s.ensureConfigured(); err != nil {
		return err
	}
	if !VerifySubscriptionToken(s.tokenSecret, subscriberID, PurposeUnsubscribe, token) {
		return ErrInvalidToken
	}
	return s.queries.UnsubscribeByID(subscriberID)
}

// GetStatus reports whether userID has a confirmed subscription.
func (s *SubscriptionService) GetStatus(ctx context.Context, userID int) (bool, error) {
	return s.queries.IsConfirmedSubscriber(userID)
}

// ensureConfigured refuses to go on without the secret that signs the links in
// emails and the address they point at. An empty secret would still sign, but
// anyone could forge the result.
func (s *SubscriptionService) ensureConfigured() error {
	if s.tokenSecret == "" || s.frontendURL == "" {
		return email.ErrNotConfigured
	}
	return nil
}

// PostIDByPath resolves a post's path_identifier to its id.
func (s *SubscriptionService) PostIDByPath(path string) (int, error) {
	id, err := s.queries.GetPostIDByPath(path)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrPostNotFound
	}
	return id, err
}

// broadcastEmail builds the new-post email for one recipient. Its link points
// at the post's page in the language of the content the title comes from.
func (s *SubscriptionService) broadcastEmail(post queries.BroadcastPost, subscriberID int, to, subjectPrefix string) (email.Message, error) {
	postTitle := post.Title.String
	if postTitle == "" {
		postTitle = post.Path
	}

	unsubToken := GenerateSubscriptionToken(s.tokenSecret, subscriberID, PurposeUnsubscribe)
	data := BroadcastEmailData{
		PostTitle:       postTitle,
		Author:          post.Author,
		Description:     postservices.FrontmatterDescription(post.Content),
		SiteURL:         s.frontendURL,
		PostURL:         fmt.Sprintf("%s/%s/blog/%s/", s.frontendURL, post.Lang, post.Path),
		UnsubscribeLink: fmt.Sprintf("%s/unsubscribe?sid=%d&token=%s", s.frontendURL, subscriberID, unsubToken),
	}
	body, err := RenderBroadcast(data)
	if err != nil {
		return email.Message{}, err
	}
	return email.Message{
		To:       to,
		Subject:  subjectPrefix + postTitle,
		HTMLBody: body,
		TextBody: RenderBroadcastText(data),
		// Mail clients show their own "Unsubscribe" button from this header.
		Headers: map[string]string{"List-Unsubscribe": "<" + data.UnsubscribeLink + ">"},
	}, nil
}

func (s *SubscriptionService) postForBroadcast(postID int) (queries.BroadcastPost, error) {
	post, err := s.queries.GetVisiblePostForBroadcast(postID)
	if errors.Is(err, sql.ErrNoRows) {
		return post, ErrPostNotFound
	}
	return post, err
}

// Broadcast sends a new-post notification to every confirmed subscriber the
// post's earlier broadcasts have not reached, and records each one it reaches.
// Running it again therefore never emails anyone twice, and finishes a run
// that was cut short. A failure sending to one recipient is logged and does
// not abort the batch; that recipient is retried on the next run.
func (s *SubscriptionService) Broadcast(ctx context.Context, postID int) (BroadcastResult, error) {
	var result BroadcastResult
	if err := s.ensureConfigured(); err != nil {
		return result, err
	}
	post, err := s.postForBroadcast(postID)
	if err != nil {
		return result, err
	}
	recipients, err := s.queries.ListBroadcastRecipients(postID)
	if err != nil {
		return result, err
	}

	for _, r := range recipients {
		if r.Delivered {
			result.Skipped++
			continue
		}
		msg, err := s.broadcastEmail(post, r.ID, r.Email, "")
		if err != nil {
			return result, err
		}
		if err := s.sender.Send(ctx, msg); err != nil {
			log.Printf("broadcast: failed to send to subscriber %d: %v", r.ID, err)
			result.Failed++
			continue
		}
		result.Sent++
		// The email is out; if recording it fails, say so but go on, so one
		// bad write does not stop the rest from being emailed.
		if err := s.queries.RecordDelivery(postID, r.ID); err != nil {
			log.Printf("broadcast: sent to subscriber %d but could not record it: %v", r.ID, err)
		}
	}

	return result, nil
}

// SendTestBroadcast sends the post's new-post email to one address, marked as a
// test, to check the real thing before it goes out. It is not recorded, so it
// does not stand in for the broadcast.
func (s *SubscriptionService) SendTestBroadcast(ctx context.Context, postID int, to string) error {
	if err := s.ensureConfigured(); err != nil {
		return err
	}
	post, err := s.postForBroadcast(postID)
	if err != nil {
		return err
	}
	// Subscriber 0 does not exist, so its unsubscribe link does nothing.
	msg, err := s.broadcastEmail(post, 0, to, "[Test] ")
	if err != nil {
		return err
	}
	return s.sender.Send(ctx, msg)
}

// sendConfirmEmail generates a confirmation token and link for subscriberID
// and emails it to to.
func (s *SubscriptionService) sendConfirmEmail(ctx context.Context, subscriberID int, to string) error {
	token := GenerateSubscriptionToken(s.tokenSecret, subscriberID, PurposeConfirm)
	link := fmt.Sprintf("%s/subscribe/confirm?sid=%d&token=%s", s.frontendURL, subscriberID, token)
	data := ConfirmEmailData{Link: link, SiteURL: s.frontendURL}
	body, err := RenderConfirm(data)
	if err != nil {
		return err
	}
	return s.sender.Send(ctx, email.Message{
		To:       to,
		Subject:  "Confirm your subscription",
		HTMLBody: body,
		TextBody: RenderConfirmText(data),
	})
}
