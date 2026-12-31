package services

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"arkana/features/search/models"

	_ "github.com/mattn/go-sqlite3"
)

// fakeTagIndex stands in for one Meilisearch index: facetHits is what the
// facet search over tag slugs answers, posts holds the tags of every post.
type fakeTagIndex struct {
	facetHits []models.TagHit
	posts     [][]string
	searches  []map[string]any
}

func (f *fakeTagIndex) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	switch r.URL.Path {
	case "/indexes/posts_es/facet-search", "/indexes/posts_en/facet-search":
		hits := []map[string]any{}
		for _, h := range f.facetHits {
			hits = append(hits, map[string]any{"value": h.Tag, "count": h.Count})
		}
		json.NewEncoder(w).Encode(map[string]any{"facetHits": hits})
	case "/indexes/posts_es/search", "/indexes/posts_en/search":
		f.searches = append(f.searches, body)
		hits := []map[string]any{}
		for _, tags := range f.posts {
			hits = append(hits, map[string]any{"tags": tags})
		}
		json.NewEncoder(w).Encode(map[string]any{"hits": hits})
	default:
		http.NotFound(w, r)
	}
}

func newTagSearchService(t *testing.T, index *fakeTagIndex) *SearchService {
	t.Helper()

	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })

	_, err = db.Exec(`
		CREATE TABLE tags (id INTEGER PRIMARY KEY, slug TEXT UNIQUE NOT NULL);
		CREATE TABLE tag_translations (tag_id INTEGER NOT NULL, lang TEXT NOT NULL, name TEXT NOT NULL);
		INSERT INTO tags (id, slug) VALUES (1, 'cryptography'), (2, 'ellipticCurves'), (3, 'zeroKnowledgeProofs'), (4, 'unused');
		INSERT INTO tag_translations (tag_id, lang, name) VALUES
			(1, 'es', 'Criptografía'),
			(2, 'es', 'Curvas Elípticas'),
			(2, 'en', 'Elliptic Curves'),
			(3, 'es', 'Pruebas de Conocimiento-Cero'),
			(4, 'es', 'Criptomonedas');
	`)
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(index)
	t.Cleanup(server.Close)

	return NewSearchService(db, server.URL, "key")
}

func searchTags(t *testing.T, s *SearchService, lang, query string) []models.TagHit {
	t.Helper()

	result, err := s.SearchTags(lang, query)
	if err != nil {
		t.Fatalf("SearchTags(%q, %q): %v", lang, query, err)
	}
	return result.Tags
}

func TestSearchTagsMatchesTranslatedNames(t *testing.T) {
	posts := [][]string{
		{"cryptography", "ellipticCurves"},
		{"cryptography", "zeroKnowledgeProofs"},
		{"cryptography"},
	}
	cryptography := models.TagHit{Tag: "cryptography", Count: 3}
	curves := models.TagHit{Tag: "ellipticCurves", Count: 1}
	proofs := models.TagHit{Tag: "zeroKnowledgeProofs", Count: 1}

	tests := []struct {
		name  string
		query string
		want  []models.TagHit
	}{
		{name: "accented word", query: "criptografía", want: []models.TagHit{cryptography}},
		{name: "without accents, any case", query: "CRIPTOGRAFIA", want: []models.TagHit{cryptography}},
		{name: "later word of the name", query: "elípticas", want: []models.TagHit{curves}},
		{name: "several words, last one partial", query: "curvas elip", want: []models.TagHit{curves}},
		{name: "space matches a hyphen", query: "conocimiento cero", want: []models.TagHit{proofs}},
		{name: "several tags, most used first", query: "c", want: []models.TagHit{cryptography, curves, proofs}},
		{name: "middle of a word", query: "grafía", want: []models.TagHit{}},
		{name: "only punctuation", query: "--", want: []models.TagHit{}},
		{name: "tag without posts", query: "criptomonedas", want: []models.TagHit{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTagSearchService(t, &fakeTagIndex{posts: posts})

			got := searchTags(t, s, "es", tt.query)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("tags = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSearchTagsOnlyMatchesNamesOfTheRequestedLanguage(t *testing.T) {
	s := newTagSearchService(t, &fakeTagIndex{posts: [][]string{{"cryptography"}}})

	if got := searchTags(t, s, "en", "criptografía"); len(got) != 0 {
		t.Errorf("tags = %+v, want none", got)
	}
}

func TestSearchTagsKeepsSlugMatches(t *testing.T) {
	index := &fakeTagIndex{
		facetHits: []models.TagHit{{Tag: "ellipticCurves", Count: 2}},
		posts:     [][]string{{"cryptography"}, {"cryptography"}, {"cryptography"}},
	}
	s := newTagSearchService(t, index)

	got := searchTags(t, s, "es", "c")

	want := []models.TagHit{{Tag: "cryptography", Count: 3}, {Tag: "ellipticCurves", Count: 2}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tags = %+v, want %+v", got, want)
	}

	// Only the tags the facet search didn't already count are looked up.
	wantFilter := `tags IN ["cryptography", "unused", "zeroKnowledgeProofs"]`
	if len(index.searches) != 1 || index.searches[0]["filter"] != wantFilter {
		t.Errorf("searches = %v, want one filtered by %s", index.searches, wantFilter)
	}
}

func TestSearchTagsWithoutQueryReturnsTheMostUsedTags(t *testing.T) {
	index := &fakeTagIndex{facetHits: []models.TagHit{{Tag: "cryptography", Count: 3}}}
	s := newTagSearchService(t, index)

	got := searchTags(t, s, "es", "")

	if want := index.facetHits; !reflect.DeepEqual(got, want) {
		t.Errorf("tags = %+v, want %+v", got, want)
	}
	if len(index.searches) != 0 {
		t.Errorf("searches = %v, want none", index.searches)
	}
}
