package tests

import (
	"arkana/features/posts/models"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type importRead struct {
	Path   string `json:"path"`
	ReadAt string `json:"read_at,omitempty"`
}

func postImport(t *testing.T, router http.Handler, token string, reads []importRead) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]any{"reads": reads})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/posts/reads/import", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func recentReads(t *testing.T, router http.Handler, token string) []models.FlaggedPost {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/posts/reads/recent", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("recent reads status = %d; body: %s", rec.Code, rec.Body.String())
	}
	var items []models.FlaggedPost
	if err := json.NewDecoder(rec.Body).Decode(&items); err != nil {
		t.Fatal(err)
	}
	return items
}

func importedCount(t *testing.T, rec *httptest.ResponseRecorder) int {
	t.Helper()
	var resp struct {
		Imported int `json:"imported"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	return resp.Imported
}

func TestImportReadsHandler(t *testing.T) {
	db := setupTestDB(t)
	router := setupRouter(t, db)
	userID := insertTestUser(t, db, "importer@example.com")
	token := generateTestJWT(t, userID, "importer@example.com")
	otherID := insertTestUser(t, db, "importer-other@example.com")
	otherToken := generateTestJWT(t, otherID, "importer-other@example.com")
	insertTestPost(t, db, "imp-a")
	insertTestPost(t, db, "imp-b")
	insertTestPost(t, db, "imp-c")

	t.Run("rejects an unauthenticated request", func(t *testing.T) {
		rec := postImport(t, router, "", []importRead{{Path: "imp-a"}})
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rec.Code)
		}
	})

	t.Run("imports reads with their original times, newest first", func(t *testing.T) {
		rec := postImport(t, router, token, []importRead{
			{Path: "imp-a", ReadAt: "2026-11-01T10:00:00Z"},
			{Path: "imp-b", ReadAt: "2026-11-03T10:00:00Z"},
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
		}
		if got := importedCount(t, rec); got != 2 {
			t.Errorf("imported = %d, want 2", got)
		}

		items := recentReads(t, router, token)
		if len(items) != 2 || items[0].Path != "imp-b" || items[1].Path != "imp-a" {
			t.Fatalf("items = %+v, want [imp-b, imp-a]", items)
		}
		want := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
		if !items[0].CreatedAt.Equal(want) {
			t.Errorf("imp-b read at %v, want %v", items[0].CreatedAt, want)
		}
	})

	t.Run("does not double count or move a read the account already has", func(t *testing.T) {
		rec := postImport(t, router, token, []importRead{
			{Path: "imp-a", ReadAt: "2026-11-20T10:00:00Z"},
			{Path: "imp-c", ReadAt: "2026-11-05T10:00:00Z"},
		})
		if got := importedCount(t, rec); got != 1 {
			t.Errorf("imported = %d, want 1 (only imp-c is new)", got)
		}

		items := recentReads(t, router, token)
		if len(items) != 3 {
			t.Fatalf("items = %+v, want 3 reads", items)
		}
		if items[2].Path != "imp-a" || items[2].CreatedAt.Day() != 1 {
			t.Errorf("imp-a should keep its original Nov 1 read time and stay the oldest, got %+v", items)
		}
	})

	t.Run("imports the same batch twice without duplicating", func(t *testing.T) {
		batch := []importRead{{Path: "imp-a"}, {Path: "imp-b"}, {Path: "imp-c"}}
		rec := postImport(t, router, token, batch)
		if got := importedCount(t, rec); got != 0 {
			t.Errorf("imported = %d, want 0", got)
		}
		if got := len(recentReads(t, router, token)); got != 3 {
			t.Errorf("reads = %d, want 3", got)
		}
	})

	t.Run("collapses duplicate paths inside one batch", func(t *testing.T) {
		insertTestPost(t, db, "imp-dup")
		rec := postImport(t, router, otherToken, []importRead{
			{Path: "imp-dup", ReadAt: "2026-11-02T10:00:00Z"},
			{Path: "imp-dup", ReadAt: "2026-11-09T10:00:00Z"},
		})
		if got := importedCount(t, rec); got != 1 {
			t.Errorf("imported = %d, want 1", got)
		}
		items := recentReads(t, router, otherToken)
		if len(items) != 1 || items[0].CreatedAt.Day() != 2 {
			t.Errorf("items = %+v, want one read at the earliest time (Nov 2)", items)
		}
	})

	t.Run("skips paths that are not published posts", func(t *testing.T) {
		freshID := insertTestUser(t, db, "importer-fresh@example.com")
		freshToken := generateTestJWT(t, freshID, "importer-fresh@example.com")
		rec := postImport(t, router, freshToken, []importRead{
			{Path: "imp-a"},
			{Path: "does/not/exist"},
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}
		if got := importedCount(t, rec); got != 1 {
			t.Errorf("imported = %d, want 1", got)
		}
		var posts int
		db.QueryRow("SELECT COUNT(*) FROM posts WHERE path_identifier = 'does/not/exist'").Scan(&posts)
		if posts != 0 {
			t.Error("an unknown path must not create a post row")
		}
	})

	t.Run("does not let a future time outrank a real read", func(t *testing.T) {
		futureID := insertTestUser(t, db, "importer-future@example.com")
		futureToken := generateTestJWT(t, futureID, "importer-future@example.com")
		postImport(t, router, futureToken, []importRead{{Path: "imp-a", ReadAt: "2999-01-01T00:00:00Z"}})
		items := recentReads(t, router, futureToken)
		if len(items) != 1 || items[0].CreatedAt.After(time.Now().Add(time.Minute)) {
			t.Errorf("items = %+v, want the read clamped to now", items)
		}
	})

	t.Run("only touches the caller's reads", func(t *testing.T) {
		if got := len(recentReads(t, router, otherToken)); got != 1 {
			t.Errorf("other user reads = %d, want 1 (only imp-dup)", got)
		}
	})

	t.Run("accepts an empty batch", func(t *testing.T) {
		rec := postImport(t, router, token, []importRead{})
		if rec.Code != http.StatusOK || importedCount(t, rec) != 0 {
			t.Errorf("status = %d body = %s, want 200 with imported 0", rec.Code, rec.Body.String())
		}
	})
}

func TestImportReadsHandlerValidation(t *testing.T) {
	db := setupTestDB(t)
	router := setupRouter(t, db)
	userID := insertTestUser(t, db, "importval@example.com")
	token := generateTestJWT(t, userID, "importval@example.com")
	insertTestPost(t, db, "val-a")

	tooMany := make([]importRead, 501)
	for i := range tooMany {
		tooMany[i] = importRead{Path: fmt.Sprintf("p-%d", i)}
	}

	cases := []struct {
		name  string
		reads []importRead
	}{
		{"more reads than the cap", tooMany},
		{"an empty path", []importRead{{Path: ""}}},
		{"an overlong path", []importRead{{Path: string(bytes.Repeat([]byte("a"), 300))}}},
		{"a malformed time", []importRead{{Path: "val-a", ReadAt: "yesterday"}}},
	}
	for _, tc := range cases {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			rec := postImport(t, router, token, tc.reads)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400; body: %s", rec.Code, rec.Body.String())
			}
			if got := len(recentReads(t, router, token)); got != 0 {
				t.Errorf("a rejected batch must import nothing, got %d reads", got)
			}
		})
	}

	t.Run("rejects a body that is not JSON", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/posts/reads/import", bytes.NewReader([]byte("nope")))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", rec.Code)
		}
	})
}
