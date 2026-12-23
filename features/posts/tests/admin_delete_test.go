package tests

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	notifservices "arkana/features/notifications/services"
	"arkana/features/posts/models"
	"arkana/features/posts/services"
)

const deletePath = "understanding-ai/linear-models"

func newAdminService(db *sql.DB, indexer *fakeIndexer) *services.AdminPostService {
	postSvc := services.NewPostService(db, notifservices.NewNotificationService(db))
	return services.NewAdminPostService(db, postSvc, indexer, &fakeTagChecker{}, newFakeWriterResolver())
}

// seedPost creates a post with one content row per language.
func seedPost(t *testing.T, db *sql.DB, path string, langs ...string) int {
	t.Helper()
	postID := insertTestPost(t, db, path)
	for _, lang := range langs {
		insertPostContent(t, db, postID, lang, path+".md", "body", true)
	}
	return postID
}

func addToReadingList(t *testing.T, db *sql.DB, slug, postPath string) {
	t.Helper()
	list, err := db.Exec("INSERT INTO reading_lists (slug) VALUES (?)", slug)
	if err != nil {
		t.Fatal(err)
	}
	listID, _ := list.LastInsertId()
	module, err := db.Exec("INSERT INTO reading_list_modules (reading_list_id) VALUES (?)", listID)
	if err != nil {
		t.Fatal(err)
	}
	moduleID, _ := module.LastInsertId()
	if _, err := db.Exec("INSERT INTO reading_list_items (module_id, post_path) VALUES (?, ?)", moduleID, postPath); err != nil {
		t.Fatal(err)
	}
}

func isDeleted(t *testing.T, db *sql.DB, lang, path string) bool {
	t.Helper()
	var deletedAt sql.NullString
	if err := db.QueryRow(
		"SELECT deleted_at FROM post_contents WHERE lang = ? AND path = ?", lang, path+".md",
	).Scan(&deletedAt); err != nil {
		t.Fatal(err)
	}
	return deletedAt.Valid
}

func TestAdminPostServiceDelete(t *testing.T) {
	t.Run("marks only that language deleted, keeps the row and likes, and removes it from search", func(t *testing.T) {
		db := setupTestDB(t)
		indexer := &fakeIndexer{}
		postID := seedPost(t, db, deletePath, "en", "es")
		userID := insertTestUser(t, db, "reader@example.com")
		if _, err := db.Exec("INSERT INTO post_likes (post_id, user_id) VALUES (?, ?)", postID, userID); err != nil {
			t.Fatal(err)
		}

		if err := newAdminService(db, indexer).Delete("en", deletePath); err != nil {
			t.Fatal(err)
		}

		if !isDeleted(t, db, "en", deletePath) {
			t.Error("en row is not marked deleted")
		}
		if isDeleted(t, db, "es", deletePath) {
			t.Error("es row is marked deleted, want only en")
		}
		if want := []string{"en/" + deletePath}; !slices.Equal(indexer.removed, want) {
			t.Errorf("removed from search = %v, want %v", indexer.removed, want)
		}
		var likes int
		db.QueryRow("SELECT COUNT(*) FROM post_likes WHERE post_id = ?", postID).Scan(&likes)
		if likes != 1 {
			t.Errorf("likes = %d, want 1 (kept)", likes)
		}
	})

	t.Run("leaves the post in place when search fails, so it can be run again", func(t *testing.T) {
		db := setupTestDB(t)
		seedPost(t, db, deletePath, "en")
		searchDown := errors.New("search down")

		err := newAdminService(db, &fakeIndexer{failErr: searchDown}).Delete("en", deletePath)

		if !errors.Is(err, searchDown) {
			t.Fatalf("err = %v, want the search error", err)
		}
		if isDeleted(t, db, "en", deletePath) {
			t.Error("row is marked deleted although search still has the post")
		}
	})

	t.Run("reports a post that is not published, after clearing any stray search document", func(t *testing.T) {
		db := setupTestDB(t)
		indexer := &fakeIndexer{}

		err := newAdminService(db, indexer).Delete("en", deletePath)

		if !errors.Is(err, services.ErrPostNotPublished) {
			t.Fatalf("err = %v, want ErrPostNotPublished", err)
		}
		if want := []string{"en/" + deletePath}; !slices.Equal(indexer.removed, want) {
			t.Errorf("removed from search = %v, want %v", indexer.removed, want)
		}
	})

	t.Run("reports an already deleted post as not published", func(t *testing.T) {
		db := setupTestDB(t)
		seedPost(t, db, deletePath, "en")
		svc := newAdminService(db, &fakeIndexer{})
		if err := svc.Delete("en", deletePath); err != nil {
			t.Fatal(err)
		}

		if err := svc.Delete("en", deletePath); !errors.Is(err, services.ErrPostNotPublished) {
			t.Fatalf("err = %v, want ErrPostNotPublished", err)
		}
	})

	t.Run("refuses to delete the last language while reading lists point to the post", func(t *testing.T) {
		db := setupTestDB(t)
		indexer := &fakeIndexer{}
		seedPost(t, db, deletePath, "en")
		addToReadingList(t, db, "understanding-ai", deletePath)
		addToReadingList(t, db, "math", deletePath)

		err := newAdminService(db, indexer).Delete("en", deletePath)

		if !errors.Is(err, services.ErrPostInReadingList) {
			t.Fatalf("err = %v, want ErrPostInReadingList", err)
		}
		if !strings.Contains(err.Error(), "math, understanding-ai") {
			t.Errorf("err = %q, want it to name the lists", err)
		}
		if isDeleted(t, db, "en", deletePath) || len(indexer.removed) != 0 {
			t.Error("a refused delete must change nothing")
		}
	})

	t.Run("deletes a language of a listed post while another one remains", func(t *testing.T) {
		db := setupTestDB(t)
		seedPost(t, db, deletePath, "en", "es")
		addToReadingList(t, db, "understanding-ai", deletePath)

		if err := newAdminService(db, &fakeIndexer{}).Delete("es", deletePath); err != nil {
			t.Fatal(err)
		}
		if !isDeleted(t, db, "es", deletePath) {
			t.Error("es row is not marked deleted")
		}
	})

	t.Run("rejects a malformed language or path without touching search", func(t *testing.T) {
		db := setupTestDB(t)
		indexer := &fakeIndexer{}
		svc := newAdminService(db, indexer)

		for _, input := range [][2]string{
			{"", deletePath},
			{"english", deletePath},
			{"en/documents?", deletePath},
			{"en", ""},
			{"en", "../secrets"},
			{"en", "a//b"},
			{"en", deletePath + ".md"},
		} {
			if err := svc.Delete(input[0], input[1]); !errors.Is(err, services.ErrInvalidPost) {
				t.Errorf("Delete(%q, %q) = %v, want ErrInvalidPost", input[0], input[1], err)
			}
		}
		if len(indexer.removed) != 0 {
			t.Errorf("removed from search = %v, want nothing", indexer.removed)
		}
	})

	t.Run("publishing a deleted post again restores it", func(t *testing.T) {
		db := setupTestDB(t)
		svc := newAdminService(db, &fakeIndexer{})
		input := services.PublishInput{Path: deletePath, Lang: "en", RawContent: "---\nauthor: test-writer\n---\nbody\n"}
		if err := svc.Publish(input); err != nil {
			t.Fatal(err)
		}
		if err := svc.Delete("en", deletePath); err != nil {
			t.Fatal(err)
		}

		if err := svc.Publish(input); err != nil {
			t.Fatal(err)
		}

		if isDeleted(t, db, "en", deletePath) {
			t.Error("row is still marked deleted after publishing again")
		}
	})
}

func TestDeletedPostsAreNotServed(t *testing.T) {
	t.Run("the content pull skips them and does not count them", func(t *testing.T) {
		db := setupTestDB(t)
		seedPost(t, db, deletePath, "en")
		seedPost(t, db, "understanding-ai/classification", "en")
		if err := newAdminService(db, &fakeIndexer{}).Delete("en", deletePath); err != nil {
			t.Fatal(err)
		}
		postSvc := services.NewPostService(db, notifservices.NewNotificationService(db))

		items, total, err := postSvc.ListContentPage(10, 0)
		if err != nil {
			t.Fatal(err)
		}

		if total != 1 || len(items) != 1 || items[0].Path != "understanding-ai/classification.md" {
			t.Errorf("total = %d, items = %v, want only classification", total, items)
		}
	})

	t.Run("a post deleted in every language counts as missing", func(t *testing.T) {
		db := setupTestDB(t)
		seedPost(t, db, "a/gone", "en", "es")
		seedPost(t, db, "a/half", "en", "es")
		insertTestPost(t, db, "a/no-content")
		svc := newAdminService(db, &fakeIndexer{})
		for _, target := range [][2]string{{"en", "a/gone"}, {"es", "a/gone"}, {"en", "a/half"}} {
			if err := svc.Delete(target[0], target[1]); err != nil {
				t.Fatal(err)
			}
		}
		postSvc := services.NewPostService(db, notifservices.NewNotificationService(db))

		missing, err := postSvc.MissingPaths([]string{"a/gone", "a/half", "a/no-content"})
		if err != nil {
			t.Fatal(err)
		}

		if want := []string{"a/gone"}; !slices.Equal(missing, want) {
			t.Errorf("missing = %v, want %v", missing, want)
		}
	})
}

func TestDeleteHandler(t *testing.T) {
	send := func(t *testing.T, db *sql.DB, lang, path string, signed bool) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(models.DeletePostRequest{Path: path, Lang: lang})
		req := httptest.NewRequest("DELETE", "/api/admin/posts", bytes.NewReader(body))
		if signed {
			for k, v := range signAdminRequest(testAdminSecret, body) {
				req.Header.Set(k, v)
			}
		}
		rec := httptest.NewRecorder()
		setupRouter(t, db).ServeHTTP(rec, req)
		return rec
	}

	t.Run("deletes a post", func(t *testing.T) {
		db := setupTestDB(t)
		seedPost(t, db, deletePath, "en")

		rec := send(t, db, "en", deletePath, true)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}
		var resp models.DeletePostResponse
		json.NewDecoder(rec.Body).Decode(&resp)
		if !resp.Deleted || !isDeleted(t, db, "en", deletePath) {
			t.Errorf("deleted = %v, want the row marked and deleted = true", resp.Deleted)
		}
	})

	t.Run("rejects an unsigned request", func(t *testing.T) {
		db := setupTestDB(t)
		seedPost(t, db, deletePath, "en")

		rec := send(t, db, "en", deletePath, false)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rec.Code)
		}
		if isDeleted(t, db, "en", deletePath) {
			t.Error("an unsigned request deleted the post")
		}
	})

	t.Run("answers with a status that says why it did nothing", func(t *testing.T) {
		db := setupTestDB(t)
		seedPost(t, db, "a/listed", "en")
		addToReadingList(t, db, "math", "a/listed")

		for _, c := range []struct {
			lang, path, wantBody string
			want                 int
		}{
			{"en", "../x", "invalid", http.StatusBadRequest},
			{"en", "a/unknown", "not published", http.StatusNotFound},
			{"en", "a/listed", "math", http.StatusConflict},
		} {
			rec := send(t, db, c.lang, c.path, true)
			if rec.Code != c.want || !strings.Contains(rec.Body.String(), c.wantBody) {
				t.Errorf("%s/%s: status = %d, body = %s; want %d mentioning %q", c.lang, c.path, rec.Code, rec.Body.String(), c.want, c.wantBody)
			}
		}
	})
}
