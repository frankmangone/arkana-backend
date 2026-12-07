package subscriptions

import (
	"arkana/config"
	"arkana/shared/email"
	"reflect"
	"testing"
)

func configured() *config.Config {
	return &config.Config{
		FrontendURL:             "https://arkana.test",
		ResendAPIKey:            "key",
		ResendFromEmail:         "noreply@arkana.test",
		SubscriptionTokenSecret: "secret",
	}
}

func TestMissingEmailSettings(t *testing.T) {
	t.Run("is empty when everything is set", func(t *testing.T) {
		if got := missingEmailSettings(configured()); len(got) != 0 {
			t.Errorf("got %v, want none", got)
		}
	})

	t.Run("names each missing setting by its environment variable", func(t *testing.T) {
		got := missingEmailSettings(&config.Config{})
		want := []string{"FRONTEND_URL", "RESEND_API_KEY", "RESEND_FROM_EMAIL", "SUBSCRIPTION_TOKEN_SECRET"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("names only the ones that are missing", func(t *testing.T) {
		cfg := configured()
		cfg.ResendAPIKey = ""
		got := missingEmailSettings(cfg)
		if !reflect.DeepEqual(got, []string{"RESEND_API_KEY"}) {
			t.Errorf("got %v", got)
		}
	})
}

func TestNewSender(t *testing.T) {
	t.Run("is the real provider, throttled, when its settings are present", func(t *testing.T) {
		if _, ok := newSender(configured()).(*email.ThrottledSender); !ok {
			t.Error("want a ThrottledSender")
		}
	})

	t.Run("refuses to send, rather than call the provider, without its key", func(t *testing.T) {
		cfg := configured()
		cfg.ResendAPIKey = ""
		if _, ok := newSender(cfg).(email.UnconfiguredSender); !ok {
			t.Error("want an UnconfiguredSender")
		}
	})

	t.Run("refuses to send without a from address", func(t *testing.T) {
		cfg := configured()
		cfg.ResendFromEmail = ""
		if _, ok := newSender(cfg).(email.UnconfiguredSender); !ok {
			t.Error("want an UnconfiguredSender")
		}
	})
}
