package tests

import (
	"arkana/features/posts/models"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestToggleLikeHandler(t *testing.T) {
	db := setupTestDB(t)
	router := setupRouter(t, db)
	userID := insertTestUser(t, db, "liker@example.com")
	token := generateTestJWT(t, userID, "liker@example.com")
	insertTestPost(t, db, "test-path")

	t.Run("likes a post", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/posts/test-path/like", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}

		var resp models.ToggleLikeResponse
		json.NewDecoder(rec.Body).Decode(&resp)
		if !resp.Liked {
			t.Error("liked = false, want true")
		}
		if resp.LikeCount != 1 {
			t.Errorf("like_count = %d, want 1", resp.LikeCount)
		}
	})

	t.Run("unlikes on second call", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/posts/test-path/like", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		var resp models.ToggleLikeResponse
		json.NewDecoder(rec.Body).Decode(&resp)
		if resp.Liked {
			t.Error("liked = true, want false")
		}
		if resp.LikeCount != 0 {
			t.Errorf("like_count = %d, want 0", resp.LikeCount)
		}
	})

	t.Run("rejects unauthenticated request", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/posts/test-path/like", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rec.Code)
		}
	})
}

func TestCreateCommentHandler(t *testing.T) {
	db := setupTestDB(t)
	router := setupRouter(t, db)
	userID := insertTestUser(t, db, "commenter@example.com")
	token := generateTestJWT(t, userID, "commenter@example.com")
	insertTestPost(t, db, "my-post")

	t.Run("creates a comment", func(t *testing.T) {
		body := strings.NewReader(`{"body":"great post"}`)
		req := httptest.NewRequest("POST", "/api/posts/my-post/comments", body)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body: %s", rec.Code, rec.Body.String())
		}

		var comment models.Comment
		json.NewDecoder(rec.Body).Decode(&comment)
		if comment.Body != "great post" {
			t.Errorf("body = %q, want %q", comment.Body, "great post")
		}
		if comment.ParentID != nil {
			t.Errorf("parent_id = %v, want nil", comment.ParentID)
		}
	})

	t.Run("creates a reply", func(t *testing.T) {
		parentBody := strings.NewReader(`{"body":"parent"}`)
		req := httptest.NewRequest("POST", "/api/posts/my-post/comments", parentBody)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		var parent models.Comment
		json.NewDecoder(rec.Body).Decode(&parent)

		replyBody := strings.NewReader(fmt.Sprintf(`{"body":"reply","parent_id":%d}`, parent.ID))
		req = httptest.NewRequest("POST", "/api/posts/my-post/comments", replyBody)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body: %s", rec.Code, rec.Body.String())
		}

		var child models.Comment
		json.NewDecoder(rec.Body).Decode(&child)
		if child.ParentID == nil || *child.ParentID != parent.ID {
			t.Errorf("parent_id = %v, want %d", child.ParentID, parent.ID)
		}
	})

	t.Run("rejects empty body", func(t *testing.T) {
		body := strings.NewReader(`{"body":""}`)
		req := httptest.NewRequest("POST", "/api/posts/my-post/comments", body)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400; body: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("rejects unauthenticated request", func(t *testing.T) {
		body := strings.NewReader(`{"body":"test"}`)
		req := httptest.NewRequest("POST", "/api/posts/my-post/comments", body)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rec.Code)
		}
	})

	t.Run("rejects comment exceeding max length", func(t *testing.T) {
		longBody := strings.Repeat("x", 1001)
		body := strings.NewReader(fmt.Sprintf(`{"body":%q}`, longBody))
		req := httptest.NewRequest("POST", "/api/posts/my-post/comments", body)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400; body: %s", rec.Code, rec.Body.String())
		}
	})
}

func TestGetCommentsHandler(t *testing.T) {
	db := setupTestDB(t)
	router := setupRouter(t, db)
	userID := insertTestUser(t, db, "author@example.com")
	token := generateTestJWT(t, userID, "author@example.com")

	t.Run("returns 404 for non-existent post", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/posts/non-existent/comments", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404; body: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("returns empty list for post with no comments", func(t *testing.T) {
		insertTestPost(t, db, "no-comments-post")

		req := httptest.NewRequest("GET", "/api/posts/no-comments-post/comments", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}

		var resp models.CommentsResponse
		json.NewDecoder(rec.Body).Decode(&resp)

		if resp.Total != 0 {
			t.Errorf("total = %d, want 0", resp.Total)
		}
		if len(resp.Comments) != 0 {
			t.Errorf("comments length = %d, want 0", len(resp.Comments))
		}
	})

	t.Run("returns comments with author username", func(t *testing.T) {
		insertTestPost(t, db, "commented-post")

		body := strings.NewReader(`{"body":"test comment"}`)
		req := httptest.NewRequest("POST", "/api/posts/commented-post/comments", body)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("create comment failed: status = %d; body: %s", rec.Code, rec.Body.String())
		}

		req = httptest.NewRequest("GET", "/api/posts/commented-post/comments", nil)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}

		var resp models.CommentsResponse
		json.NewDecoder(rec.Body).Decode(&resp)

		if resp.Total != 1 {
			t.Errorf("total = %d, want 1", resp.Total)
		}
		if len(resp.Comments) != 1 {
			t.Fatalf("comments length = %d, want 1", len(resp.Comments))
		}
		if resp.Comments[0].Body != "test comment" {
			t.Errorf("body = %q, want %q", resp.Comments[0].Body, "test comment")
		}
		if resp.Comments[0].AuthorUsername == "" {
			t.Error("author_username is empty")
		}
	})
}

func TestGetPostInfoHandler(t *testing.T) {
	db := setupTestDB(t)
	router := setupRouter(t, db)

	t.Run("returns 404 for non-existent post", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/posts/non-existent-post/info", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404; body: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("returns post info for existing post", func(t *testing.T) {
		insertTestPost(t, db, "existing-post")

		req := httptest.NewRequest("GET", "/api/posts/existing-post/info", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}

		var resp models.PostInfoResponse
		json.NewDecoder(rec.Body).Decode(&resp)

		if resp.Path != "existing-post" {
			t.Errorf("path = %q, want %q", resp.Path, "existing-post")
		}
		if resp.LikeCount != 0 {
			t.Errorf("like_count = %d, want 0", resp.LikeCount)
		}
		if resp.Liked {
			t.Error("liked = true, want false")
		}
	})

	t.Run("returns liked status for authenticated user", func(t *testing.T) {
		insertTestPost(t, db, "liked-post")
		uid := insertTestUser(t, db, "likerinfo@example.com")
		tok := generateTestJWT(t, uid, "likerinfo@example.com")

		req := httptest.NewRequest("POST", "/api/posts/liked-post/like", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("like failed: status = %d; body: %s", rec.Code, rec.Body.String())
		}

		req = httptest.NewRequest("GET", "/api/posts/liked-post/info", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}

		var resp models.PostInfoResponse
		json.NewDecoder(rec.Body).Decode(&resp)

		if resp.LikeCount != 1 {
			t.Errorf("like_count = %d, want 1", resp.LikeCount)
		}
		if !resp.Liked {
			t.Error("liked = false, want true")
		}
	})

	t.Run("returns read status for authenticated user", func(t *testing.T) {
		insertTestPost(t, db, "read-info-post")
		uid := insertTestUser(t, db, "readinfo@example.com")
		tok := generateTestJWT(t, uid, "readinfo@example.com")

		req := httptest.NewRequest("POST", "/api/posts/read-info-post/read", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("mark read failed: status = %d; body: %s", rec.Code, rec.Body.String())
		}

		req = httptest.NewRequest("GET", "/api/posts/read-info-post/info", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}

		var resp models.PostInfoResponse
		json.NewDecoder(rec.Body).Decode(&resp)

		if !resp.Read {
			t.Error("read = false, want true")
		}
	})

	t.Run("does not reveal another user's status through ?user=", func(t *testing.T) {
		insertTestPost(t, db, "private-status-post")
		ownerID := insertTestUser(t, db, "owner@example.com")
		ownerTok := generateTestJWT(t, ownerID, "owner@example.com")
		for _, action := range []string{"like", "read"} {
			req := httptest.NewRequest("POST", "/api/posts/private-status-post/"+action, nil)
			req.Header.Set("Authorization", "Bearer "+ownerTok)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s failed: status = %d; body: %s", action, rec.Code, rec.Body.String())
			}
		}

		otherID := insertTestUser(t, db, "snoop@example.com")
		otherTok := generateTestJWT(t, otherID, "snoop@example.com")

		cases := map[string]string{
			"anonymous":          "",
			"a different user":   "Bearer " + otherTok,
			"an invalid token":   "Bearer not-a-real-token",
			"a malformed header": "Basic abc",
		}
		for name, authHeader := range cases {
			req := httptest.NewRequest("GET", fmt.Sprintf("/api/posts/private-status-post/info?user=%d", ownerID), nil)
			if authHeader != "" {
				req.Header.Set("Authorization", authHeader)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("%s: status = %d, want 200; body: %s", name, rec.Code, rec.Body.String())
			}
			var resp models.PostInfoResponse
			json.NewDecoder(rec.Body).Decode(&resp)
			if resp.Liked || resp.Read {
				t.Errorf("%s: liked=%v read=%v, want both false (?user= must be ignored)", name, resp.Liked, resp.Read)
			}
			if resp.LikeCount != 1 {
				t.Errorf("%s: like_count = %d, want 1 (the count stays public)", name, resp.LikeCount)
			}
		}
	})

	t.Run("handles paths with slashes", func(t *testing.T) {
		insertTestPost(t, db, "category/my-post")

		req := httptest.NewRequest("GET", "/api/posts/category/my-post/info", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}

		var resp models.PostInfoResponse
		json.NewDecoder(rec.Body).Decode(&resp)

		if resp.Path != "category/my-post" {
			t.Errorf("path = %q, want %q", resp.Path, "category/my-post")
		}
	})
}

func TestToggleReadHandler(t *testing.T) {
	db := setupTestDB(t)
	router := setupRouter(t, db)
	userID := insertTestUser(t, db, "readhandler@example.com")
	token := generateTestJWT(t, userID, "readhandler@example.com")
	insertTestPost(t, db, "read-path")

	t.Run("marks a post read", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/posts/read-path/read", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}

		var resp models.ToggleReadResponse
		json.NewDecoder(rec.Body).Decode(&resp)
		if !resp.Read {
			t.Error("read = false, want true")
		}
	})

	t.Run("marks unread on second call", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/posts/read-path/read", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		var resp models.ToggleReadResponse
		json.NewDecoder(rec.Body).Decode(&resp)
		if resp.Read {
			t.Error("read = true, want false")
		}
	})

	t.Run("rejects unauthenticated request", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/posts/read-path/read", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rec.Code)
		}
	})
}

func TestGetReadStatusesHandler(t *testing.T) {
	db := setupTestDB(t)
	router := setupRouter(t, db)
	userID := insertTestUser(t, db, "batchhandler@example.com")
	token := generateTestJWT(t, userID, "batchhandler@example.com")
	insertTestPost(t, db, "batch-a")
	insertTestPost(t, db, "batch-b")

	t.Run("returns read statuses for given paths", func(t *testing.T) {
		readReq := httptest.NewRequest("POST", "/api/posts/batch-a/read", nil)
		readReq.Header.Set("Authorization", "Bearer "+token)
		readRec := httptest.NewRecorder()
		router.ServeHTTP(readRec, readReq)
		if readRec.Code != http.StatusOK {
			t.Fatalf("mark read failed: status = %d; body: %s", readRec.Code, readRec.Body.String())
		}

		req := httptest.NewRequest("GET", "/api/posts/reads?paths=batch-a&paths=batch-b", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}

		var statuses map[string]bool
		json.NewDecoder(rec.Body).Decode(&statuses)
		if !statuses["batch-a"] {
			t.Error("batch-a = false, want true")
		}
		if statuses["batch-b"] {
			t.Error("batch-b = true, want false")
		}
	})

	t.Run("rejects unauthenticated request", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/posts/reads?paths=batch-a", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rec.Code)
		}
	})
}

func TestListRecentReadsHandler(t *testing.T) {
	db := setupTestDB(t)
	router := setupRouter(t, db)
	userID := insertTestUser(t, db, "recentreads@example.com")
	token := generateTestJWT(t, userID, "recentreads@example.com")
	otherID := insertTestUser(t, db, "recentreads-other@example.com")
	otherToken := generateTestJWT(t, otherID, "recentreads-other@example.com")
	insertTestPost(t, db, "recent-a")
	insertTestPost(t, db, "recent-b")
	insertTestPost(t, db, "recent-saved")

	post := func(path, action, tok string) {
		req := httptest.NewRequest("POST", "/api/posts/"+path+"/"+action, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s failed: status = %d; body: %s", action, path, rec.Code, rec.Body.String())
		}
	}
	post("recent-a", "read", token)
	post("recent-b", "read", token)
	post("recent-saved", "bookmark", token)
	post("recent-a", "read", otherToken)

	t.Run("returns only the caller's reads, newest first", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/posts/reads/recent", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}

		var items []models.FlaggedPost
		json.NewDecoder(rec.Body).Decode(&items)
		if len(items) != 2 || items[0].Path != "recent-b" || items[1].Path != "recent-a" {
			t.Errorf("items = %+v, want [recent-b, recent-a] (bookmarks and other users excluded)", items)
		}
	})

	t.Run("returns an empty array, not null, when nothing was read", func(t *testing.T) {
		emptyID := insertTestUser(t, db, "recentreads-empty@example.com")
		emptyToken := generateTestJWT(t, emptyID, "recentreads-empty@example.com")
		req := httptest.NewRequest("GET", "/api/posts/reads/recent", nil)
		req.Header.Set("Authorization", "Bearer "+emptyToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if strings.TrimSpace(rec.Body.String()) != "[]" {
			t.Errorf("body = %q, want []", rec.Body.String())
		}
	})

	t.Run("rejects unauthenticated request", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/posts/reads/recent", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rec.Code)
		}
	})
}

func TestToggleBookmarkHandler(t *testing.T) {
	db := setupTestDB(t)
	router := setupRouter(t, db)
	userID := insertTestUser(t, db, "bookmarkhandler@example.com")
	token := generateTestJWT(t, userID, "bookmarkhandler@example.com")
	insertTestPost(t, db, "bookmark-path")

	t.Run("bookmarks a post", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/posts/bookmark-path/bookmark", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}

		var resp models.ToggleBookmarkResponse
		json.NewDecoder(rec.Body).Decode(&resp)
		if !resp.Bookmarked {
			t.Error("bookmarked = false, want true")
		}
	})

	t.Run("removes the bookmark on second call", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/posts/bookmark-path/bookmark", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		var resp models.ToggleBookmarkResponse
		json.NewDecoder(rec.Body).Decode(&resp)
		if resp.Bookmarked {
			t.Error("bookmarked = true, want false")
		}
	})

	t.Run("rejects unauthenticated request", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/posts/bookmark-path/bookmark", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rec.Code)
		}
	})
}

func TestListBookmarksHandler(t *testing.T) {
	db := setupTestDB(t)
	router := setupRouter(t, db)
	userID := insertTestUser(t, db, "listhandler@example.com")
	token := generateTestJWT(t, userID, "listhandler@example.com")
	otherID := insertTestUser(t, db, "listhandler-other@example.com")
	otherToken := generateTestJWT(t, otherID, "listhandler-other@example.com")
	insertTestPost(t, db, "list-a")
	insertTestPost(t, db, "list-b")

	bookmark := func(path, tok string) {
		req := httptest.NewRequest("POST", "/api/posts/"+path+"/bookmark", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("bookmark %s failed: status = %d; body: %s", path, rec.Code, rec.Body.String())
		}
	}
	bookmark("list-a", token)
	bookmark("list-b", token)
	bookmark("list-a", otherToken)

	t.Run("returns only the caller's bookmarks, newest first", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/posts/bookmarks", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}

		var items []models.FlaggedPost
		json.NewDecoder(rec.Body).Decode(&items)
		if len(items) != 2 || items[0].Path != "list-b" || items[1].Path != "list-a" {
			t.Errorf("items = %+v, want [list-b, list-a]", items)
		}
	})

	t.Run("returns an empty array, not null, when there are none", func(t *testing.T) {
		emptyID := insertTestUser(t, db, "listhandler-empty@example.com")
		emptyToken := generateTestJWT(t, emptyID, "listhandler-empty@example.com")
		req := httptest.NewRequest("GET", "/api/posts/bookmarks", nil)
		req.Header.Set("Authorization", "Bearer "+emptyToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if strings.TrimSpace(rec.Body.String()) != "[]" {
			t.Errorf("body = %q, want []", rec.Body.String())
		}
	})

	t.Run("rejects unauthenticated request", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/posts/bookmarks", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rec.Code)
		}
	})
}
