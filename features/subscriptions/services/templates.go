package services

import (
	"bytes"
	"embed"
	"html/template"
	"strings"
)

//go:embed templates/*.html
var templateFS embed.FS

// mustParse builds an independent template set from the shared layout
// plus one content file, so each email's "content" definition can't
// collide with another's when parsed.
func mustParse(contentFile string) *template.Template {
	return template.Must(template.New("layout").ParseFS(
		templateFS, "templates/layout.html", "templates/"+contentFile,
	))
}

var confirmTmpl = mustParse("confirm.html")
var broadcastTmpl = mustParse("broadcast.html")

// ConfirmEmailData is the template data for the subscription-confirmation
// email.
type ConfirmEmailData struct {
	Link string
	// SiteURL is where the site, and so its logo, is served from.
	SiteURL string
}

// BroadcastEmailData is the template data for the new-post broadcast
// email.
type BroadcastEmailData struct {
	PostTitle string
	// Author is the writer's name; empty when the post has none.
	Author string
	// Description is the post's own summary; empty when it has none.
	Description     string
	PostURL         string
	UnsubscribeLink string
	// SiteURL is where the site, and so its logo, is served from.
	SiteURL string
}

// render executes tmpl's "layout" definition with data and returns the
// resulting HTML.
func render(tmpl *template.Template, data any) (string, error) {
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "layout", data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// RenderConfirm renders the subscription-confirmation email body.
func RenderConfirm(data ConfirmEmailData) (string, error) {
	return render(confirmTmpl, data)
}

// RenderBroadcast renders the new-post broadcast email body.
func RenderBroadcast(data BroadcastEmailData) (string, error) {
	return render(broadcastTmpl, data)
}

// RenderBroadcastText renders the plain-text alternative of the new-post email.
func RenderBroadcastText(data BroadcastEmailData) string {
	var b strings.Builder
	b.WriteString(data.PostTitle + "\n")
	if data.Author != "" {
		b.WriteString("by " + data.Author + "\n")
	}
	b.WriteString("\n")
	if data.Description != "" {
		b.WriteString(data.Description + "\n\n")
	}
	b.WriteString("Read it here: " + data.PostURL + "\n\n")
	b.WriteString("--\nUnsubscribe: " + data.UnsubscribeLink + "\n")
	return b.String()
}

// RenderConfirmText renders the plain-text alternative of the confirmation email.
func RenderConfirmText(data ConfirmEmailData) string {
	return "Confirm your subscription to Arkana by opening this link:\n\n" + data.Link +
		"\n\nIf you did not ask for this, you can ignore this email.\n"
}
