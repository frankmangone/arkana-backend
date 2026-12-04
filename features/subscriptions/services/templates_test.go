package services

import (
	"strings"
	"testing"
)

func TestRenderConfirm(t *testing.T) {
	html, err := RenderConfirm(ConfirmEmailData{
		Link:    "https://arkana.test/subscribe/confirm?sid=1&token=abc",
		SiteURL: "https://arkana.test",
	})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(html, `src="https://arkana.test/logo.png"`) {
		t.Error("expected the header logo to be loaded from the site")
	}
	if !strings.Contains(html, "https://arkana.test/subscribe/confirm?sid=1") {
		t.Error("expected rendered HTML to include the confirm link")
	}
	if !strings.Contains(html, "token=abc") {
		t.Error("expected rendered HTML to include the confirm token")
	}
	if strings.Contains(html, "{{") {
		t.Error("expected no unrendered template syntax in the output")
	}
}

func broadcastData() BroadcastEmailData {
	return BroadcastEmailData{
		PostTitle:       "Hashing 101",
		Author:          "Frank Mangone",
		Description:     "How a function can fingerprint anything",
		PostURL:         "https://arkana.test/en/blog/cryptography-101/hashing/",
		UnsubscribeLink: "https://arkana.test/unsubscribe?sid=1&token=xyz",
		SiteURL:         "https://arkana.test",
	}
}

func TestRenderBroadcast(t *testing.T) {
	html, err := RenderBroadcast(broadcastData())
	if err != nil {
		t.Fatal(err)
	}

	for want, why := range map[string]string{
		"Hashing 101": "the post title",
		`href="https://arkana.test/en/blog/cryptography-101/hashing/"`: "the post link",
		"https://arkana.test/unsubscribe?sid=1":                        "the unsubscribe link",
		"token=xyz":                                                    "the unsubscribe token",
		`src="https://arkana.test/logo.png"`:                           "the logo, loaded from the site",
		"How a function can fingerprint anything":                      "the description",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("expected rendered HTML to include %s (%q)", why, want)
		}
	}
	if strings.Contains(html, "data:image") {
		t.Error("expected no inlined image: Gmail does not show data: URIs")
	}
	if strings.Contains(html, "{{") {
		t.Error("expected no unrendered template syntax in the output")
	}
}

func TestRenderBroadcastLayout(t *testing.T) {
	html, err := RenderBroadcast(broadcastData())
	if err != nil {
		t.Fatal(err)
	}

	t.Run("puts the title on its own line, not after a label with a colon", func(t *testing.T) {
		if strings.Contains(html, "New post available:") {
			t.Error("the label should not run into the title with a colon")
		}
		if !strings.Contains(html, "New post available") {
			t.Error("expected a label above the title")
		}
		label := strings.Index(html, "New post available")
		title := strings.Index(html, "Hashing 101")
		author := strings.Index(html, "by Frank Mangone")
		description := strings.LastIndex(html, "How a function can fingerprint anything") // the visible one, after the hidden preview
		button := strings.Index(html, "Read it")
		if !(label < title && title < author && author < description && description < button) {
			t.Errorf("want label, title, byline, description, button in that order; got %d %d %d %d %d", label, title, author, description, button)
		}
	})

	t.Run("sets the description smaller than body text", func(t *testing.T) {
		description := strings.LastIndex(html, "How a function can fingerprint anything")
		paragraph := html[strings.LastIndex(html[:description], "<p"):description]
		if !strings.Contains(paragraph, "font-size:14px") {
			t.Errorf("description paragraph is not 14px: %s", paragraph)
		}
	})

	t.Run("fills the inbox preview with the description", func(t *testing.T) {
		hidden := strings.Index(html, "display:none")
		if hidden == -1 || hidden > strings.Index(html, "New post available") {
			t.Fatal("expected a hidden preview line before the visible content")
		}
		if !strings.Contains(html[hidden:], "How a function can fingerprint anything") {
			t.Error("expected the preview line to carry the description")
		}
	})

	t.Run("uses the subscribe modal's background", func(t *testing.T) {
		for _, want := range []string{"background-color:#120e1b", "linear-gradient(to bottom, rgba(39,15,87,0.4), rgba(39,15,87,0))"} {
			if !strings.Contains(html, want) {
				t.Errorf("expected %q", want)
			}
		}
	})
}

func TestRenderBroadcastWithoutAuthor(t *testing.T) {
	data := broadcastData()
	data.Author = ""
	html, err := RenderBroadcast(data)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "by ") {
		t.Error("expected no byline without an author")
	}
}

func TestRenderBroadcastWithoutDescription(t *testing.T) {
	data := broadcastData()
	data.Description = ""
	html, err := RenderBroadcast(data)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html, "Hashing 101") || !strings.Contains(html, "Read it") {
		t.Error("expected the title and button without a description")
	}
	hidden := strings.Index(html, "display:none")
	if hidden == -1 || !strings.Contains(html[hidden:strings.Index(html, "New post available")], "Hashing 101") {
		t.Error("expected the preview line to fall back to the title")
	}
}

func TestRenderBroadcastEscapesPostText(t *testing.T) {
	data := broadcastData()
	data.PostTitle = "<script>alert(1)</script>"
	data.Author = "<b onmouseover=alert(1)>x</b>"
	data.Description = `"><img src=x onerror=alert(1)>`
	html, err := RenderBroadcast(data)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "<script>") || strings.Contains(html, "<img src=x") || strings.Contains(html, "<b onmouseover") {
		t.Error("post text must not be able to inject markup")
	}
}
