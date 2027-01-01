package tests

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"arkana/features/concepts/models"
	"arkana/features/concepts/services"
)

// concept builds a payload whose English file has the given frontmatter lines.
func concept(slug string, lines ...string) models.ConceptPayload {
	return models.ConceptPayload{
		Slug:         slug,
		Translations: map[string]string{"en": file(lines...)},
	}
}

func file(lines ...string) string {
	return "---\n" + strings.Join(lines, "\n") + "\n---\nBody text.\n"
}

// valid is a concept that passes on its own; extra lines are appended.
func valid(slug string, extra ...string) models.ConceptPayload {
	return concept(slug, append([]string{
		"title: " + slug, "summary: About " + slug + ".",
		"area: cryptography", "taughtBy: [zk/sigma]",
	}, extra...)...)
}

func TestReplaceConcepts(t *testing.T) {
	t.Run("publishes and lists a concept with its links and translations", func(t *testing.T) {
		svc := services.NewConceptService(setupTestDB(t))
		schnorr := concept("schnorr",
			"title: Schnorr protocol", "summary: Prove a discrete log.",
			"area: zero-knowledge", "aliases: [Schnorr identification]",
			"requires: [sigma, logs]", "kindOf: sigma",
			"taughtBy: [zk/sigma, zk/sum-check]")
		schnorr.Translations["es"] = file("title: Protocolo de Schnorr", "summary: Prueba.")

		n, err := svc.Replace([]models.ConceptPayload{schnorr, valid("sigma"), valid("logs")})
		if err != nil || n != 3 {
			t.Fatalf("Replace = %d, %v", n, err)
		}
		got, err := svc.List()
		if err != nil {
			t.Fatal(err)
		}

		if slugs := slugsOf(got); !reflect.DeepEqual(slugs, []string{"logs", "schnorr", "sigma"}) {
			t.Fatalf("slugs = %v", slugs)
		}
		sigma := "sigma"
		want := models.Concept{
			Slug: "schnorr", Area: "zero-knowledge",
			Requires: []string{"sigma", "logs"}, KindOf: &sigma,
			TaughtBy: []string{"zk/sigma", "zk/sum-check"},
			Translations: map[string]models.Translation{
				"en": {Title: "Schnorr protocol", Summary: "Prove a discrete log.",
					Aliases: []string{"Schnorr identification"}, Body: "Body text.\n"},
				"es": {Title: "Protocolo de Schnorr", Summary: "Prueba.",
					Aliases: []string{}, Body: "Body text.\n"},
			},
		}
		if !reflect.DeepEqual(got[1], want) {
			t.Errorf("concept = %#v\nwant %#v", got[1], want)
		}
		if got[0].Requires == nil || got[0].KindOf != nil {
			t.Errorf("empty links: requires = %#v, kindOf = %v", got[0].Requires, got[0].KindOf)
		}
	})

	t.Run("a second publish removes concepts that are no longer sent", func(t *testing.T) {
		svc := services.NewConceptService(setupTestDB(t))
		mustReplace(t, svc, valid("a"), valid("b", "requires: [a]"))
		mustReplace(t, svc, valid("c"))

		got, err := svc.List()
		if err != nil {
			t.Fatal(err)
		}
		if slugs := slugsOf(got); !reflect.DeepEqual(slugs, []string{"c"}) {
			t.Fatalf("slugs = %v", slugs)
		}
		if len(got[0].Requires) != 0 {
			t.Errorf("requires = %v", got[0].Requires)
		}
	})

	t.Run("repeated links are stored once", func(t *testing.T) {
		svc := services.NewConceptService(setupTestDB(t))
		mustReplace(t, svc, valid("a"), concept("b",
			"title: B", "summary: B.", "area: cryptography",
			"requires: [a, a]", "taughtBy: [zk/sigma, zk/sigma]"))

		got, err := svc.List()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got[1].Requires, []string{"a"}) ||
			!reflect.DeepEqual(got[1].TaughtBy, []string{"zk/sigma"}) {
			t.Errorf("requires = %v, taughtBy = %v", got[1].Requires, got[1].TaughtBy)
		}
	})

	t.Run("does not list an article deleted after the publish", func(t *testing.T) {
		db := setupTestDB(t)
		svc := services.NewConceptService(db)
		mustReplace(t, svc, valid("a"))
		if _, err := db.Exec("UPDATE post_contents SET deleted_at = CURRENT_TIMESTAMP WHERE post_id = 2"); err != nil {
			t.Fatal(err)
		}

		got, err := svc.List()
		if err != nil {
			t.Fatal(err)
		}
		if got[0].TaughtBy == nil || len(got[0].TaughtBy) != 0 {
			t.Errorf("taughtBy = %#v", got[0].TaughtBy)
		}
	})
}

func TestReplaceRejectsAndKeepsPreviousData(t *testing.T) {
	base := []string{"title: X", "summary: X.", "area: cryptography", "taughtBy: [zk/sigma]"}
	with := func(replace, line string) models.ConceptPayload {
		lines := []string{}
		for _, l := range base {
			if replace == "" || !strings.HasPrefix(l, replace+":") {
				lines = append(lines, l)
			}
		}
		if line != "" {
			lines = append(lines, line)
		}
		return concept("bad", lines...)
	}
	noEnglish := models.ConceptPayload{Slug: "bad", Translations: map[string]string{"es": file(base...)}}
	untitledSpanish := with("", "")
	untitledSpanish.Translations["es"] = file("summary: X.")

	cases := []struct {
		name     string
		payloads []models.ConceptPayload
		want     string
	}{
		{"empty set", nil, "no concepts"},
		{"bad slug", []models.ConceptPayload{valid("Bad Slug")}, "Bad Slug: slug"},
		{"duplicate slug", []models.ConceptPayload{valid("bad"), valid("bad")}, "bad: duplicate slug"},
		{"no english file", []models.ConceptPayload{noEnglish}, "bad: missing en file"},
		{"missing title", []models.ConceptPayload{with("title", "")}, "bad: en: missing title"},
		{"missing summary", []models.ConceptPayload{with("summary", "")}, "bad: en: missing summary"},
		{"untitled translation", []models.ConceptPayload{untitledSpanish}, "bad: es: missing title"},
		{"missing taughtBy", []models.ConceptPayload{with("taughtBy", "")}, "bad: missing taughtBy"},
		{"bad area", []models.ConceptPayload{with("area", "area: cooking")}, `bad: unknown area "cooking"`},
		{"unknown requires", []models.ConceptPayload{with("", "requires: [x]")}, `bad: unknown requires "x"`},
		{"unknown kindOf", []models.ConceptPayload{with("", "kindOf: x")}, `bad: unknown kindOf "x"`},
		{"kind of itself", []models.ConceptPayload{with("", "kindOf: bad")}, "bad: kindOf itself"},
		{"unknown post", []models.ConceptPayload{with("taughtBy", "taughtBy: [zk/nope]")}, `bad: unknown taughtBy post "zk/nope"`},
		{"deleted post", []models.ConceptPayload{with("taughtBy", "taughtBy: [zk/deleted]")}, `bad: unknown taughtBy post "zk/deleted"`},
		{"self loop", []models.ConceptPayload{with("", "requires: [bad]")}, "loop in requires: bad -> bad"},
		{"two step loop", []models.ConceptPayload{valid("a", "requires: [b]"), valid("b", "requires: [a]")}, "loop in requires: a -> b -> a"},
		{"misspelt field", []models.ConceptPayload{with("", "require: [x]")}, "bad: en: invalid frontmatter"},
		{"requires not a list", []models.ConceptPayload{with("", "requires: x")}, "bad: en: invalid frontmatter"},
		{"no frontmatter", []models.ConceptPayload{{Slug: "bad", Translations: map[string]string{"en": "Just text."}}}, "bad: en: missing frontmatter"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := services.NewConceptService(setupTestDB(t))
			mustReplace(t, svc, valid("kept"))

			_, err := svc.Replace(tc.payloads)

			var invalid models.ValidationError
			if !errors.As(err, &invalid) {
				t.Fatalf("err = %v, want a ValidationError", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %q, want it to contain %q", err, tc.want)
			}
			got, listErr := svc.List()
			if listErr != nil {
				t.Fatal(listErr)
			}
			if slugs := slugsOf(got); !reflect.DeepEqual(slugs, []string{"kept"}) {
				t.Errorf("slugs = %v, want the earlier set", slugs)
			}
		})
	}

	t.Run("lists every problem at once", func(t *testing.T) {
		svc := services.NewConceptService(setupTestDB(t))

		_, err := svc.Replace([]models.ConceptPayload{
			valid("a", "requires: [x]"), valid("b", "kindOf: y"),
		})

		for _, want := range []string{`a: unknown requires "x"`, `b: unknown kindOf "y"`} {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("err = %v, want it to contain %q", err, want)
			}
		}
	})
}

func mustReplace(t *testing.T, svc *services.ConceptService, payloads ...models.ConceptPayload) {
	t.Helper()
	if _, err := svc.Replace(payloads); err != nil {
		t.Fatal(err)
	}
}

func slugsOf(concepts []models.Concept) []string {
	slugs := []string{}
	for _, c := range concepts {
		slugs = append(slugs, c.Slug)
	}
	return slugs
}
