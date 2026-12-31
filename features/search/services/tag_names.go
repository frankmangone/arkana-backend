package services

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"arkana/features/search/models"
)

// maxCountedPosts is Meilisearch's default maxTotalHits, the most posts one
// search can return.
const maxCountedPosts = 1000

type meiliTagCountRequest struct {
	Filter               string   `json:"filter"`
	Limit                int      `json:"limit"`
	AttributesToRetrieve []string `json:"attributesToRetrieve"`
}

// searchTagNames returns the tags, other than those already in found, that
// have a word of their name in lang starting with term (see foldName). Posts
// are counted from the search hits because facet counts stop at 100 values.
// Tags no post carries are left out.
func (s *SearchService) searchTagNames(lang, term string, found []models.TagHit) ([]models.TagHit, error) {
	names, err := s.queries.TagNames(lang)
	if err != nil {
		return nil, fmt.Errorf("failed to read tag names: %w", err)
	}

	var slugs []string
	for _, n := range names {
		alreadyFound := slices.ContainsFunc(found, func(h models.TagHit) bool { return h.Tag == n.Slug })
		if !alreadyFound && strings.Contains(" "+foldName(n.Name), " "+term) {
			slugs = append(slugs, n.Slug)
		}
	}
	if len(slugs) == 0 {
		return nil, nil
	}

	reqBody := meiliTagCountRequest{
		Filter:               buildTagFilter(slugs, false),
		Limit:                maxCountedPosts,
		AttributesToRetrieve: []string{"tags"},
	}
	var raw meiliSearchResponse
	if err := s.postMeili(fmt.Sprintf("%s/indexes/posts_%s/search", s.host, lang), reqBody, &raw); err != nil {
		return nil, err
	}

	counts := map[string]int{}
	for _, post := range raw.Hits {
		for _, tag := range post.Tags {
			counts[tag]++
		}
	}

	var tags []models.TagHit
	for _, slug := range slugs {
		if counts[slug] > 0 {
			tags = append(tags, models.TagHit{Tag: slug, Count: counts[slug]})
		}
	}
	return tags, nil
}

// foldName reduces a tag name or a typed term to lowercase, unaccented words
// separated by single spaces, so "Curvas Elípticas" and "curvas elipticas"
// compare equal.
func foldName(s string) string {
	words := strings.FieldsFunc(norm.NFD.String(strings.ToLower(s)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.Is(unicode.Mn, r)
	})
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, strings.Join(words, " "))
}
