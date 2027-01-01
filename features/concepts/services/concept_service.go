// Package services validates and stores the concept graph. A publish replaces
// the whole set, or changes nothing.
package services

import (
	"database/sql"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"arkana/features/concepts/models"
	"arkana/features/concepts/queries"
	postqueries "arkana/features/posts/queries"
	dbpkg "arkana/shared/db"
)

var (
	slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	areas       = []string{"mathematics", "cryptography", "zero-knowledge", "blockchain"}
)

type ConceptService struct {
	db      *sql.DB
	queries queries.ConceptQueries
}

func NewConceptService(db *sql.DB) *ConceptService {
	return &ConceptService{db: db, queries: queries.NewSQLConceptQueries(db)}
}

// Replace swaps the stored concepts for payloads in one transaction. It returns
// a models.ValidationError, and changes nothing, if any concept is wrong.
func (s *ConceptService) Replace(payloads []models.ConceptPayload) (int, error) {
	concepts, problems := parseConcepts(payloads)
	problems = append(problems, checkLinks(concepts)...)

	err := dbpkg.Transact(s.db, func(tx *sql.Tx) error {
		posts := postqueries.NewSQLPostQueries(tx)

		var paths []string
		for _, c := range concepts {
			paths = append(paths, c.TaughtBy...)
		}
		missing, err := posts.MissingPaths(paths)
		if err != nil {
			return err
		}
		for _, c := range concepts {
			for _, path := range c.TaughtBy {
				if slices.Contains(missing, path) {
					problems = append(problems, fmt.Sprintf("%s: unknown taughtBy post %q", c.Slug, path))
				}
			}
		}
		if len(problems) > 0 {
			return models.ValidationError{Problems: problems}
		}

		postIDs, err := posts.GetIDsByPaths(paths)
		if err != nil {
			return err
		}
		return s.queries.WithTx(tx).Replace(concepts, postIDs)
	})
	if err != nil {
		return 0, err
	}
	return len(concepts), nil
}

// List returns every concept with its links and translations, ordered by slug.
// It reads in one transaction, so a publish running at the same time cannot
// mix two sets together.
func (s *ConceptService) List() ([]models.Concept, error) {
	var concepts []models.Concept
	err := dbpkg.Transact(s.db, func(tx *sql.Tx) error {
		var err error
		concepts, err = s.queries.WithTx(tx).List()
		return err
	})
	return concepts, err
}

// parseConcepts reads each payload's files and reports what is wrong with each
// concept on its own. Links between concepts are checked by checkLinks.
func parseConcepts(payloads []models.ConceptPayload) ([]models.Concept, []string) {
	if len(payloads) == 0 {
		return nil, []string{"no concepts in the request"}
	}

	var concepts []models.Concept
	var problems []string
	seen := map[string]bool{}

	for _, p := range payloads {
		report := func(format string, args ...any) {
			problems = append(problems, p.Slug+": "+fmt.Sprintf(format, args...))
		}
		if !slugPattern.MatchString(p.Slug) {
			report("slug must be lower-case words joined by hyphens")
		}
		if seen[p.Slug] {
			report("duplicate slug")
			continue
		}
		seen[p.Slug] = true

		concept := models.Concept{Slug: p.Slug, Translations: map[string]models.Translation{}}
		if _, ok := p.Translations["en"]; !ok {
			report("missing en file")
		}
		for _, lang := range slices.Sorted(maps.Keys(p.Translations)) {
			fm, body, err := parseFile(p.Translations[lang])
			if err != nil {
				report("%s: %v", lang, err)
				continue
			}
			if strings.TrimSpace(fm.Title) == "" {
				report("%s: missing title", lang)
			}
			if strings.TrimSpace(fm.Summary) == "" {
				report("%s: missing summary", lang)
			}
			concept.Translations[lang] = models.Translation{
				Title: fm.Title, Summary: fm.Summary, Aliases: unique(fm.Aliases), Body: body,
			}

			// The graph itself is described by the English file alone.
			if lang != "en" {
				continue
			}
			concept.Area = fm.Area
			concept.Requires = unique(fm.Requires)
			concept.TaughtBy = unique(fm.TaughtBy)
			if fm.KindOf != "" {
				concept.KindOf = &fm.KindOf
			}
			if !slices.Contains(areas, fm.Area) {
				report("unknown area %q", fm.Area)
			}
			if len(fm.TaughtBy) == 0 {
				report("missing taughtBy")
			}
		}
		concepts = append(concepts, concept)
	}

	return concepts, problems
}

// checkLinks reports links to concepts that are not in the set, and loops in
// requires.
func checkLinks(concepts []models.Concept) []string {
	requires := map[string][]string{}
	for _, c := range concepts {
		requires[c.Slug] = c.Requires
	}

	var problems []string
	for _, c := range concepts {
		for _, slug := range c.Requires {
			if _, ok := requires[slug]; !ok {
				problems = append(problems, fmt.Sprintf("%s: unknown requires %q", c.Slug, slug))
			}
		}
		if c.KindOf == nil {
			continue
		}
		if *c.KindOf == c.Slug {
			problems = append(problems, c.Slug+": kindOf itself")
		} else if _, ok := requires[*c.KindOf]; !ok {
			problems = append(problems, fmt.Sprintf("%s: unknown kindOf %q", c.Slug, *c.KindOf))
		}
	}

	// Depth-first search; a concept met again while still on the path is a loop.
	done := map[string]bool{}
	var path []string
	var visit func(slug string)
	visit = func(slug string) {
		if i := slices.Index(path, slug); i >= 0 {
			loop := append(slices.Clone(path[i:]), slug)
			problems = append(problems, "loop in requires: "+strings.Join(loop, " -> "))
			return
		}
		if done[slug] {
			return
		}
		path = append(path, slug)
		for _, next := range requires[slug] {
			visit(next)
		}
		path = path[:len(path)-1]
		done[slug] = true
	}
	for _, slug := range slices.Sorted(maps.Keys(requires)) {
		visit(slug)
	}

	return problems
}

// unique returns values without repeats, in order, and never nil.
func unique(values []string) []string {
	out := []string{}
	for _, v := range values {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}
