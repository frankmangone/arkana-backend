package email

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResendSenderSend(t *testing.T) {
	t.Run("posts the message to Resend with bearer auth", func(t *testing.T) {
		var gotAuth, gotMethod, gotPath string
		var gotBody map[string]string

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			gotAuth = r.Header.Get("Authorization")
			json.NewDecoder(r.Body).Decode(&gotBody)
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		sender := &ResendSender{apiKey: "test-key", from: "noreply@arkana.dev", baseURL: server.URL, httpClient: server.Client()}

		err := sender.Send(context.Background(), Message{To: "user@example.com", Subject: "Hello", HTMLBody: "<p>hi</p>"})
		if err != nil {
			t.Fatalf("Send returned error: %v", err)
		}

		if gotMethod != http.MethodPost {
			t.Errorf("method = %q, want POST", gotMethod)
		}
		if gotPath != "/emails" {
			t.Errorf("path = %q, want /emails", gotPath)
		}
		if gotAuth != "Bearer test-key" {
			t.Errorf("Authorization = %q, want %q", gotAuth, "Bearer test-key")
		}
		if gotBody["from"] != "noreply@arkana.dev" {
			t.Errorf("from = %q, want %q", gotBody["from"], "noreply@arkana.dev")
		}
		if gotBody["to"] != "user@example.com" {
			t.Errorf("to = %q, want %q", gotBody["to"], "user@example.com")
		}
		if gotBody["subject"] != "Hello" {
			t.Errorf("subject = %q, want %q", gotBody["subject"], "Hello")
		}
		if gotBody["html"] != "<p>hi</p>" {
			t.Errorf("html = %q, want %q", gotBody["html"], "<p>hi</p>")
		}
	})

	t.Run("sends the plain-text part and extra headers when the message has them", func(t *testing.T) {
		var got struct {
			Text    string            `json:"text"`
			Headers map[string]string `json:"headers"`
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewDecoder(r.Body).Decode(&got)
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		sender := &ResendSender{apiKey: "test-key", from: "noreply@arkana.dev", baseURL: server.URL, httpClient: server.Client()}
		err := sender.Send(context.Background(), Message{
			To:       "user@example.com",
			Subject:  "Hello",
			HTMLBody: "<p>hi</p>",
			TextBody: "hi",
			Headers:  map[string]string{"List-Unsubscribe": "<https://arkana.dev/unsubscribe>"},
		})
		if err != nil {
			t.Fatalf("Send returned error: %v", err)
		}
		if got.Text != "hi" {
			t.Errorf("text = %q, want %q", got.Text, "hi")
		}
		if got.Headers["List-Unsubscribe"] != "<https://arkana.dev/unsubscribe>" {
			t.Errorf("headers = %v, want List-Unsubscribe set", got.Headers)
		}
	})

	t.Run("returns an error on a non-2xx response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"message": "invalid recipient"}`))
		}))
		defer server.Close()

		sender := &ResendSender{apiKey: "test-key", from: "noreply@arkana.dev", baseURL: server.URL, httpClient: server.Client()}

		err := sender.Send(context.Background(), Message{To: "bad@example.com", Subject: "Hello", HTMLBody: "<p>hi</p>"})
		if err == nil {
			t.Fatal("expected an error, got nil")
		}
	})

	t.Run("wraps a transport-level failure", func(t *testing.T) {
		sender := &ResendSender{apiKey: "test-key", from: "noreply@arkana.dev", baseURL: "http://127.0.0.1:0", httpClient: http.DefaultClient}

		err := sender.Send(context.Background(), Message{To: "user@example.com", Subject: "Hello", HTMLBody: "<p>hi</p>"})
		if err == nil {
			t.Fatal("expected an error, got nil")
		}
	})
}

func TestNewResendSender(t *testing.T) {
	sender := NewResendSender("key", "noreply@arkana.dev")
	if sender.baseURL != resendBaseURL {
		t.Errorf("baseURL = %q, want %q", sender.baseURL, resendBaseURL)
	}
	if sender.apiKey != "key" {
		t.Errorf("apiKey = %q, want %q", sender.apiKey, "key")
	}
}

func TestNewResendSenderShowsAName(t *testing.T) {
	tests := map[string]string{
		"a bare address gets the site's name":       "noreply@arkana.dev",
		"an address with a name keeps that name":    "Arkana Team <noreply@arkana.dev>",
		"something that is not an address is as is": "not an address",
	}
	want := map[string]string{
		"a bare address gets the site's name":       "\"Arkana\" <noreply@arkana.dev>",
		"an address with a name keeps that name":    "\"Arkana Team\" <noreply@arkana.dev>",
		"something that is not an address is as is": "not an address",
	}
	for name, from := range tests {
		t.Run(name, func(t *testing.T) {
			if got := NewResendSender("key", from).from; got != want[name] {
				t.Errorf("from = %q, want %q", got, want[name])
			}
		})
	}
}

func TestUnconfiguredSender(t *testing.T) {
	err := UnconfiguredSender{}.Send(context.Background(), Message{To: "user@example.com", Subject: "Hello", HTMLBody: "<p>hi</p>"})
	if !errors.Is(err, ErrNotConfigured) {
		t.Errorf("err = %v, want ErrNotConfigured", err)
	}
}
