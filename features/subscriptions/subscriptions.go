package subscriptions

import (
	"arkana/config"
	"arkana/features/auth/middlewares"
	"arkana/features/subscriptions/handlers"
	"arkana/features/subscriptions/services"
	"arkana/shared/adminauth"
	"arkana/shared/email"
	"database/sql"
	"log"
	"strings"

	"github.com/gorilla/mux"
)

// missingEmailSettings names, by environment variable, the settings email needs
// that are not set.
func missingEmailSettings(cfg *config.Config) []string {
	var missing []string
	for _, setting := range []struct{ env, value string }{
		{"FRONTEND_URL", cfg.FrontendURL},
		{"RESEND_API_KEY", cfg.ResendAPIKey},
		{"RESEND_FROM_EMAIL", cfg.ResendFromEmail},
		{"SUBSCRIPTION_TOKEN_SECRET", cfg.SubscriptionTokenSecret},
	} {
		if setting.value == "" {
			missing = append(missing, setting.env)
		}
	}
	return missing
}

// newSender is the Resend sender, throttled to stay under Resend's rate limit,
// or one that refuses to send when Resend's
// settings are missing, so that is clear instead of a request that cannot work.
func newSender(cfg *config.Config) email.Sender {
	if cfg.ResendAPIKey == "" || cfg.ResendFromEmail == "" {
		return email.UnconfiguredSender{}
	}
	return email.NewThrottledSender(email.NewResendSender(cfg.ResendAPIKey, cfg.ResendFromEmail), email.DefaultSendInterval)
}

// Initialize wires the subscription routes. A server without the email
// settings still starts - the rest of the site does not depend on them - but
// says so, and its email features refuse to run.
func Initialize(router *mux.Router, db *sql.DB, cfg *config.Config, auth *middlewares.AuthMiddleware, adminAuth *adminauth.AdminAuthMiddleware) {
	if missing := missingEmailSettings(cfg); len(missing) > 0 {
		log.Printf("WARNING: email is disabled; set %s to enable subscriptions and broadcasts", strings.Join(missing, ", "))
	}
	subscriptionService := services.NewSubscriptionService(db, newSender(cfg), cfg.SubscriptionTokenSecret, cfg.FrontendURL)
	handlers.RegisterRoutes(router, subscriptionService, auth, adminAuth)
}
