package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"arkana/features/subscriptions/handlers"
	"arkana/features/subscriptions/models"
	"arkana/features/subscriptions/services"
	"arkana/shared/adminauth"
	"arkana/shared/email"

	authmw "arkana/features/auth/middlewares"

	"github.com/gorilla/mux"
)

func lastMessage(t *testing.T, sender *fakeSender) email.Message {
	t.Helper()
	msgs := sender.messages()
	if len(msgs) == 0 {
		t.Fatal("no email was sent")
	}
	return msgs[len(msgs)-1]
}

func TestBroadcastLink(t *testing.T) {
	ctx := context.Background()

	t.Run("points at the post's page, in the language of the content shown", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		svc := setupService(t, db, sender)
		postID := insertTestPostInLang(t, db, "criptografia-101/hashing", "Hashing", "es")
		confirmedSubscriber(t, db, svc, "reader@example.com")

		if _, err := svc.Broadcast(ctx, postID); err != nil {
			t.Fatal(err)
		}
		want := testFrontendURL + "/es/blog/criptografia-101/hashing/"
		if !strings.Contains(lastMessage(t, sender).HTMLBody, want) {
			t.Errorf("email does not link to %s", want)
		}
	})
}

func TestBroadcastEmailContent(t *testing.T) {
	ctx := context.Background()
	const raw = "---\ntitle: Classification\ndescription: How machines learn to tell things apart\n---\n\nBody."

	t.Run("the subject is the post title alone", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		svc := setupService(t, db, sender)
		postID := insertTestPost(t, db, "understanding-ai/classification", "Understanding AI: Classification", raw)
		confirmedSubscriber(t, db, svc, "reader@example.com")

		if _, err := svc.Broadcast(ctx, postID); err != nil {
			t.Fatal(err)
		}
		if got := lastMessage(t, sender).Subject; got != "Understanding AI: Classification" {
			t.Errorf("subject = %q, want the title alone", got)
		}
	})

	t.Run("the body shows the post's description from its frontmatter", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		svc := setupService(t, db, sender)
		postID := insertTestPost(t, db, "understanding-ai/classification", "Classification", raw)
		confirmedSubscriber(t, db, svc, "reader@example.com")

		if _, err := svc.Broadcast(ctx, postID); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(lastMessage(t, sender).HTMLBody, "How machines learn to tell things apart") {
			t.Error("the description is missing from the email")
		}
	})

	t.Run("carries a plain-text version and an unsubscribe header", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		svc := setupService(t, db, sender)
		postID := insertTestPost(t, db, "understanding-ai/regression", "Regression", raw)
		setPostWriter(t, db, postID, "Frank Mangone")
		confirmedSubscriber(t, db, svc, "reader@example.com")

		if _, err := svc.Broadcast(ctx, postID); err != nil {
			t.Fatal(err)
		}
		msg := lastMessage(t, sender)
		for _, want := range []string{
			"Regression",
			"by Frank Mangone",
			"How machines learn to tell things apart",
			testFrontendURL + "/en/blog/understanding-ai/regression/",
			testFrontendURL + "/unsubscribe?sid=",
		} {
			if !strings.Contains(msg.TextBody, want) {
				t.Errorf("plain-text body is missing %q:\n%s", want, msg.TextBody)
			}
		}
		header := msg.Headers["List-Unsubscribe"]
		if !strings.HasPrefix(header, "<"+testFrontendURL+"/unsubscribe?sid=") || !strings.HasSuffix(header, ">") {
			t.Errorf("List-Unsubscribe = %q, want the unsubscribe link in angle brackets", header)
		}
		if strings.Contains(msg.TextBody, "<") {
			t.Error("the plain-text body contains markup")
		}
	})

	t.Run("the body credits the post's writer", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		svc := setupService(t, db, sender)
		postID := insertTestPost(t, db, "understanding-ai/regression", "Regression", raw)
		setPostWriter(t, db, postID, "Frank Mangone")
		confirmedSubscriber(t, db, svc, "reader@example.com")

		if _, err := svc.Broadcast(ctx, postID); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(lastMessage(t, sender).HTMLBody, "by Frank Mangone") {
			t.Error("the writer's name is missing from the email")
		}
	})

	t.Run("a post with no writer still goes out, without a byline", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		svc := setupService(t, db, sender)
		postID := insertTestPost(t, db, "understanding-ai/regression", "Regression", raw)
		confirmedSubscriber(t, db, svc, "reader@example.com")

		result, err := svc.Broadcast(ctx, postID)
		if err != nil || result.Sent != 1 {
			t.Fatalf("result = %+v, err = %v; want 1 sent", result, err)
		}
		if strings.Contains(lastMessage(t, sender).HTMLBody, ">by ") {
			t.Error("a byline was shown without a writer")
		}
	})

	t.Run("a post without a description still goes out", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		svc := setupService(t, db, sender)
		postID := insertTestPost(t, db, "understanding-ai/classification", "Classification", "Just a body.")
		confirmedSubscriber(t, db, svc, "reader@example.com")

		result, err := svc.Broadcast(ctx, postID)
		if err != nil || result.Sent != 1 {
			t.Fatalf("result = %+v, err = %v; want 1 sent", result, err)
		}
	})

	t.Run("the logo is loaded from the site in every kind of email", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		svc := setupService(t, db, sender)
		postID := insertTestPost(t, db, "understanding-ai/classification", "Classification", raw)
		confirmedSubscriber(t, db, svc, "reader@example.com") // sends a confirmation
		if _, err := svc.Broadcast(ctx, postID); err != nil {
			t.Fatal(err)
		}

		for _, msg := range sender.messages() {
			if !strings.Contains(msg.HTMLBody, `src="`+testFrontendURL+`/logo.png"`) {
				t.Errorf("%q: logo is not loaded from the site", msg.Subject)
			}
		}
	})
}

func TestBroadcastDeliveryLog(t *testing.T) {
	ctx := context.Background()

	t.Run("does not email anyone twice for the same post", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		svc := setupService(t, db, sender)
		postID := insertTestPost(t, db, "cryptography-101/hashing", "Hashing", "body")
		confirmedSubscriber(t, db, svc, "a@example.com")
		confirmedSubscriber(t, db, svc, "b@example.com")
		before := len(sender.messages())

		first, err := svc.Broadcast(ctx, postID)
		if err != nil {
			t.Fatal(err)
		}
		second, err := svc.Broadcast(ctx, postID)
		if err != nil {
			t.Fatal(err)
		}

		if first.Sent != 2 || first.Skipped != 0 {
			t.Errorf("first = %+v, want 2 sent, 0 skipped", first)
		}
		if second.Sent != 0 || second.Skipped != 2 {
			t.Errorf("second = %+v, want 0 sent, 2 skipped", second)
		}
		if got := len(sender.messages()) - before; got != 2 {
			t.Errorf("emails sent = %d, want 2", got)
		}
	})

	t.Run("a rerun sends only to those a failed run missed", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		svc := setupService(t, db, sender)
		postID := insertTestPost(t, db, "cryptography-101/groups", "Groups", "body")
		confirmedSubscriber(t, db, svc, "ok@example.com")
		confirmedSubscriber(t, db, svc, "fails@example.com")
		sender.failFor["fails@example.com"] = true

		first, err := svc.Broadcast(ctx, postID)
		if err != nil {
			t.Fatal(err)
		}
		if first.Sent != 1 || first.Failed != 1 {
			t.Fatalf("first = %+v, want 1 sent, 1 failed", first)
		}

		delete(sender.failFor, "fails@example.com")
		second, err := svc.Broadcast(ctx, postID)
		if err != nil {
			t.Fatal(err)
		}
		if second.Sent != 1 || second.Skipped != 1 || second.Failed != 0 {
			t.Errorf("second = %+v, want 1 sent, 1 skipped, 0 failed", second)
		}
		if lastMessage(t, sender).To != "fails@example.com" {
			t.Errorf("the rerun went to %s, want fails@example.com", lastMessage(t, sender).To)
		}
	})

	t.Run("reaches someone who confirmed after the first run", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		svc := setupService(t, db, sender)
		postID := insertTestPost(t, db, "cryptography-101/curves", "Curves", "body")
		confirmedSubscriber(t, db, svc, "early@example.com")
		if _, err := svc.Broadcast(ctx, postID); err != nil {
			t.Fatal(err)
		}

		confirmedSubscriber(t, db, svc, "late@example.com")
		result, err := svc.Broadcast(ctx, postID)
		if err != nil {
			t.Fatal(err)
		}
		if result.Sent != 1 || result.Skipped != 1 {
			t.Errorf("result = %+v, want 1 sent, 1 skipped", result)
		}
		if lastMessage(t, sender).To != "late@example.com" {
			t.Errorf("went to %s, want late@example.com", lastMessage(t, sender).To)
		}
	})

	t.Run("a different post goes to everyone again", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		svc := setupService(t, db, sender)
		one := insertTestPost(t, db, "cryptography-101/one", "One", "body")
		two := insertTestPost(t, db, "cryptography-101/two", "Two", "body")
		confirmedSubscriber(t, db, svc, "a@example.com")

		if _, err := svc.Broadcast(ctx, one); err != nil {
			t.Fatal(err)
		}
		result, err := svc.Broadcast(ctx, two)
		if err != nil {
			t.Fatal(err)
		}
		if result.Sent != 1 {
			t.Errorf("sent = %d, want 1", result.Sent)
		}
	})
}

func TestSendTestBroadcast(t *testing.T) {
	ctx := context.Background()

	t.Run("sends one marked email to the address, and only to it", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		svc := setupService(t, db, sender)
		postID := insertTestPost(t, db, "cryptography-101/hashing", "Hashing", "body")
		confirmedSubscriber(t, db, svc, "subscriber@example.com")
		before := len(sender.messages())

		if err := svc.SendTestBroadcast(ctx, postID, "me@example.com"); err != nil {
			t.Fatal(err)
		}

		msgs := sender.messages()[before:]
		if len(msgs) != 1 || msgs[0].To != "me@example.com" {
			t.Fatalf("messages = %+v, want one to me@example.com", msgs)
		}
		if msgs[0].Subject != "[Test] Hashing" {
			t.Errorf("subject = %q, want %q", msgs[0].Subject, "[Test] Hashing")
		}
		if !strings.Contains(msgs[0].HTMLBody, testFrontendURL+"/en/blog/cryptography-101/hashing/") {
			t.Error("test email does not carry the real link")
		}
	})

	t.Run("does not use up the real broadcast", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		svc := setupService(t, db, sender)
		postID := insertTestPost(t, db, "cryptography-101/hashing", "Hashing", "body")
		confirmedSubscriber(t, db, svc, "subscriber@example.com")

		if err := svc.SendTestBroadcast(ctx, postID, "me@example.com"); err != nil {
			t.Fatal(err)
		}
		result, err := svc.Broadcast(ctx, postID)
		if err != nil {
			t.Fatal(err)
		}
		if result.Sent != 1 {
			t.Errorf("sent = %d, want 1: a test must not count as a delivery", result.Sent)
		}
	})

	t.Run("reports a failed send", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		sender.failFor["me@example.com"] = true
		svc := setupService(t, db, sender)
		postID := insertTestPost(t, db, "cryptography-101/hashing", "Hashing", "body")

		if err := svc.SendTestBroadcast(ctx, postID, "me@example.com"); err == nil {
			t.Error("expected an error")
		}
	})

	t.Run("returns not found for an unknown post", func(t *testing.T) {
		db := setupTestDB(t)
		svc := setupService(t, db, newFakeSender())
		if err := svc.SendTestBroadcast(ctx, 999, "me@example.com"); err != services.ErrPostNotFound {
			t.Errorf("err = %v, want ErrPostNotFound", err)
		}
	})
}

func TestPostIDByPath(t *testing.T) {
	db := setupTestDB(t)
	svc := setupService(t, db, newFakeSender())
	postID := insertTestPost(t, db, "cryptography-101/hashing", "Hashing", "body")

	t.Run("finds the post", func(t *testing.T) {
		got, err := svc.PostIDByPath("cryptography-101/hashing")
		if err != nil || got != postID {
			t.Errorf("got (%d, %v), want (%d, nil)", got, err, postID)
		}
	})

	t.Run("reports an unknown path", func(t *testing.T) {
		if _, err := svc.PostIDByPath("nope/nothing"); err != services.ErrPostNotFound {
			t.Errorf("err = %v, want ErrPostNotFound", err)
		}
	})
}

func TestEmailNotConfigured(t *testing.T) {
	ctx := context.Background()
	unconfigured := func(t *testing.T, tokenSecret, frontendURL string) (*services.SubscriptionService, *fakeSender, int) {
		db := setupTestDB(t)
		sender := newFakeSender()
		postID := insertTestPost(t, db, "cryptography-101/hashing", "Hashing", "body")
		return services.NewSubscriptionService(db, sender, tokenSecret, frontendURL), sender, postID
	}

	for name, args := range map[string][2]string{
		"no token secret": {"", testFrontendURL},
		"no frontend URL": {testTokenSecret, ""},
	} {
		t.Run(name+": broadcast refuses and sends nothing", func(t *testing.T) {
			svc, sender, postID := unconfigured(t, args[0], args[1])
			if _, err := svc.Broadcast(ctx, postID); err != email.ErrNotConfigured {
				t.Errorf("err = %v, want ErrNotConfigured", err)
			}
			if len(sender.messages()) != 0 {
				t.Error("an email was sent")
			}
		})

		t.Run(name+": test send refuses", func(t *testing.T) {
			svc, _, postID := unconfigured(t, args[0], args[1])
			if err := svc.SendTestBroadcast(ctx, postID, "me@example.com"); err != email.ErrNotConfigured {
				t.Errorf("err = %v, want ErrNotConfigured", err)
			}
		})

		t.Run(name+": signup refuses without leaving a pending subscriber", func(t *testing.T) {
			svc, _, _ := unconfigured(t, args[0], args[1])
			if err := svc.Subscribe(ctx, "new@example.com"); err != email.ErrNotConfigured {
				t.Errorf("err = %v, want ErrNotConfigured", err)
			}
		})
	}

	t.Run("a token signed with an empty secret is not accepted", func(t *testing.T) {
		db := setupTestDB(t)
		svc := services.NewSubscriptionService(db, newFakeSender(), "", testFrontendURL)
		forged := services.GenerateSubscriptionToken("", 1, services.PurposeUnsubscribe)

		if err := svc.UnsubscribeByToken(ctx, 1, forged); err != email.ErrNotConfigured {
			t.Errorf("unsubscribe err = %v, want ErrNotConfigured", err)
		}
		forged = services.GenerateSubscriptionToken("", 1, services.PurposeConfirm)
		if err := svc.ConfirmSubscription(ctx, 1, forged); err != email.ErrNotConfigured {
			t.Errorf("confirm err = %v, want ErrNotConfigured", err)
		}
	})
}

func adminBroadcast(t *testing.T, router http.Handler, req models.BroadcastRequest) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(req)
	r := httptest.NewRequest("POST", "/api/admin/subscriptions/broadcast", bytes.NewReader(body))
	for k, v := range signAdminRequest(testAdminSecret, body) {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, r)
	return rec
}

func decodeBroadcast(t *testing.T, rec *httptest.ResponseRecorder) models.BroadcastResponse {
	t.Helper()
	var resp models.BroadcastResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decoding %q: %v", rec.Body.String(), err)
	}
	return resp
}

func TestBroadcastHandlerOptions(t *testing.T) {
	setup := func(t *testing.T) (http.Handler, *fakeSender, func(string) int) {
		db := setupTestDB(t)
		sender := newFakeSender()
		router := setupRouter(t, db, sender)
		svc := setupService(t, db, sender)
		confirmedSubscriber(t, db, svc, "subscriber@example.com")
		return router, sender, func(path string) int { return insertTestPost(t, db, path, "Title", "body") }
	}

	t.Run("finds the post by its path", func(t *testing.T) {
		router, _, addPost := setup(t)
		addPost("cryptography-101/hashing")
		rec := adminBroadcast(t, router, models.BroadcastRequest{PostPath: "cryptography-101/hashing"})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
		}
		if got := decodeBroadcast(t, rec); got.Sent != 1 {
			t.Errorf("sent = %d, want 1", got.Sent)
		}
	})

	t.Run("returns 404 for an unknown path", func(t *testing.T) {
		router, _, _ := setup(t)
		rec := adminBroadcast(t, router, models.BroadcastRequest{PostPath: "nope/nothing"})
		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", rec.Code)
		}
	})

	t.Run("needs exactly one of post_id and post_path", func(t *testing.T) {
		router, sender, addPost := setup(t)
		id := addPost("cryptography-101/hashing")
		for name, req := range map[string]models.BroadcastRequest{
			"neither": {},
			"both":    {PostID: id, PostPath: "cryptography-101/hashing"},
		} {
			rec := adminBroadcast(t, router, req)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("%s: status = %d, want 400", name, rec.Code)
			}
		}
		if len(sender.messages()) != 1 { // only the signup's confirmation email
			t.Errorf("messages = %d, want just the 1 confirmation", len(sender.messages()))
		}
	})

	t.Run("rejects a test address that is not a plain email", func(t *testing.T) {
		router, _, addPost := setup(t)
		id := addPost("cryptography-101/hashing")
		for _, to := range []string{"nope", "Name <a@example.com>", "a@example.com, b@example.com"} {
			rec := adminBroadcast(t, router, models.BroadcastRequest{PostID: id, TestTo: to})
			if rec.Code != http.StatusBadRequest {
				t.Errorf("test_to %q: status = %d, want 400", to, rec.Code)
			}
		}
	})

	t.Run("a test send reaches only that address and says so", func(t *testing.T) {
		router, sender, addPost := setup(t)
		id := addPost("cryptography-101/hashing")
		before := len(sender.messages())

		rec := adminBroadcast(t, router, models.BroadcastRequest{PostID: id, TestTo: "me@example.com"})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
		}
		got := decodeBroadcast(t, rec)
		if !got.Test || got.Sent != 1 {
			t.Errorf("response = %+v, want test:true sent:1", got)
		}
		msgs := sender.messages()[before:]
		if len(msgs) != 1 || msgs[0].To != "me@example.com" {
			t.Errorf("messages = %+v", msgs)
		}
	})

	t.Run("reports who was skipped on a second run", func(t *testing.T) {
		router, _, addPost := setup(t)
		id := addPost("cryptography-101/hashing")
		adminBroadcast(t, router, models.BroadcastRequest{PostID: id})
		rec := adminBroadcast(t, router, models.BroadcastRequest{PostID: id})
		got := decodeBroadcast(t, rec)
		if rec.Code != http.StatusOK || got.Sent != 0 || got.Skipped != 1 {
			t.Errorf("status %d, response %+v; want 200, 0 sent, 1 skipped", rec.Code, got)
		}
	})

	t.Run("answers 502, with the counts, when every send failed", func(t *testing.T) {
		router, sender, addPost := setup(t)
		id := addPost("cryptography-101/hashing")
		sender.failFor["subscriber@example.com"] = true

		rec := adminBroadcast(t, router, models.BroadcastRequest{PostID: id})
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("status = %d, want 502", rec.Code)
		}
		if got := decodeBroadcast(t, rec); got.Failed != 1 || got.Sent != 0 {
			t.Errorf("response = %+v, want 1 failed", got)
		}
	})

	t.Run("answers 200 when only some sends failed", func(t *testing.T) {
		db := setupTestDB(t)
		sender := newFakeSender()
		router := setupRouter(t, db, sender)
		svc := setupService(t, db, sender)
		confirmedSubscriber(t, db, svc, "ok@example.com")
		confirmedSubscriber(t, db, svc, "fails@example.com")
		sender.failFor["fails@example.com"] = true
		id := insertTestPost(t, db, "cryptography-101/hashing", "Title", "body")

		rec := adminBroadcast(t, router, models.BroadcastRequest{PostID: id})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := decodeBroadcast(t, rec); got.Sent != 1 || got.Failed != 1 {
			t.Errorf("response = %+v, want 1 sent, 1 failed", got)
		}
	})

	t.Run("answers 503 when email is not configured", func(t *testing.T) {
		db := setupTestDB(t)
		id := insertTestPost(t, db, "cryptography-101/hashing", "Title", "body")
		svc := services.NewSubscriptionService(db, newFakeSender(), "", testFrontendURL)
		router := mux.NewRouter()
		handlers.RegisterRoutes(router, svc, authmw.NewAuthMiddleware(testJWTSecret), adminauth.NewAdminAuthMiddleware(testAdminSecret))

		rec := adminBroadcast(t, router, models.BroadcastRequest{PostID: id})
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("status = %d, want 503", rec.Code)
		}
	})
}

func TestBroadcastSkipsDeletedPosts(t *testing.T) {
	db := setupTestDB(t)
	sender := newFakeSender()
	svc := setupService(t, db, sender)
	postID := insertTestPost(t, db, "a/gone", "Gone", "body")
	confirmedSubscriber(t, db, svc, "reader@example.com")
	sentBefore := len(sender.messages())
	if _, err := db.Exec("UPDATE post_contents SET deleted_at = CURRENT_TIMESTAMP WHERE post_id = ?", postID); err != nil {
		t.Fatal(err)
	}

	_, err := svc.Broadcast(context.Background(), postID)

	if !errors.Is(err, services.ErrPostNotFound) {
		t.Errorf("err = %v, want ErrPostNotFound", err)
	}
	if got := len(sender.messages()); got != sentBefore {
		t.Errorf("sent %d emails, want none", got-sentBefore)
	}
}
