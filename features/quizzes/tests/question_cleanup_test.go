package tests

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"arkana/features/quizzes/models"
	"arkana/features/quizzes/services"
)

func setupCleanup(t *testing.T, slugs ...string) (*sql.DB, *services.QuestionService) {
	t.Helper()
	db := setupTestDB(t)
	insertTestModule(t, db, "crypto", "basics", "start", dynamicPath)
	insertTestPost(t, db, dynamicPath)
	for _, slug := range slugs {
		publishSlug(t, db, slug)
	}
	return db, services.NewQuestionService(db, &fakePostChecker{}, &fakeTagChecker{})
}

func publishSlug(t *testing.T, db *sql.DB, slug string) {
	t.Helper()
	if err := publishDynamic(t, db, strings.Replace(moduloQuestion, `"slug": "modulo"`, `"slug": "`+slug+`"`, 1)); err != nil {
		t.Fatal(err)
	}
}

// startQuiz returns how many questions a new user gets.
func startQuiz(t *testing.T, db *sql.DB, svc *services.QuizSessionService, email string) (userID int, attempt string, total int) {
	t.Helper()
	userID = insertTestUser(t, db, email)
	attempt, total, err := svc.Start(userID, "crypto", "basics")
	if err != nil {
		t.Fatal(err)
	}
	return userID, attempt, total
}

func TestCleanupQuestions(t *testing.T) {
	db, questions := setupCleanup(t, "a", "b", "c")
	sessions := services.NewQuizSessionService(db, setupTestRedis(t))
	userID, attempt, _ := startQuiz(t, db, sessions, "before@example.com")

	// The preview lists what would go, and changes nothing.
	removed, err := questions.Cleanup([]string{"a", "not-published"}, 0, false)
	if err != nil || !slices.Equal(removed, []string{"b", "c"}) {
		t.Fatalf("preview = %v, %v", removed, err)
	}
	if _, _, total := startQuiz(t, db, sessions, "preview@example.com"); total != 3 {
		t.Fatalf("the preview left %d questions, want 3", total)
	}

	removed, err = questions.Cleanup([]string{"a", "not-published"}, 0, true)
	if err != nil || !slices.Equal(removed, []string{"b", "c"}) {
		t.Fatalf("cleanup = %v, %v", removed, err)
	}
	if _, _, total := startQuiz(t, db, sessions, "after@example.com"); total != 1 {
		t.Fatalf("the cleanup left %d questions, want 1", total)
	}
	if removed, err = questions.Cleanup([]string{"a"}, 0, true); err != nil || len(removed) != 0 {
		t.Fatalf("a second cleanup removed %v, %v", removed, err)
	}

	// A quiz that had already started keeps all of its questions.
	for range 3 {
		question, _, _, done, err := sessions.Next(userID, attempt, "en")
		if err != nil || done {
			t.Fatalf("next: done = %v, %v", done, err)
		}
		result, err := sessions.Answer(userID, attempt, question.UUID, json.RawMessage(`{"values":{"result":-1}}`), false, "en")
		if err != nil || result.Explanation == nil || len(result.PostPaths) != 1 {
			t.Fatalf("answer = %+v, %v", result, err)
		}
	}
	if _, err := sessions.Complete(userID, attempt); err != nil {
		t.Fatal(err)
	}

	// Publishing a question again brings it back.
	publishSlug(t, db, "b")
	if _, _, total := startQuiz(t, db, sessions, "restored@example.com"); total != 2 {
		t.Fatalf("%d questions after publishing one again, want 2", total)
	}
}

func TestCleanupQuestionsHandler(t *testing.T) {
	call := func(t *testing.T, db *sql.DB, secret, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/admin/questions/cleanup", bytes.NewReader([]byte(body)))
		for k, v := range signAdminRequest(secret, []byte(body)) {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		setupQuizRouter(t, db).ServeHTTP(w, req)
		return w
	}
	live := func(t *testing.T, db *sql.DB) (n int) {
		t.Helper()
		if err := db.QueryRow("SELECT COUNT(*) FROM questions WHERE deleted_at IS NULL").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	many := []string{"keep"}
	for i := range 21 {
		many = append(many, fmt.Sprintf("old-%d", i))
	}

	for _, tt := range []struct {
		name, secret, body string
		status, live       int
	}{
		{"previews by default", testAdminSecret, `{"slugs":["keep"]}`, http.StatusOK, 22},
		{"rejects a wrong signature", "wrong", `{"slugs":["keep"],"limit":50,"apply":true}`, http.StatusUnauthorized, 22},
		{"rejects a broken body", testAdminSecret, `{"slugs":`, http.StatusBadRequest, 22},
		{"rejects an empty list", testAdminSecret, `{"slugs":[],"limit":50,"apply":true}`, http.StatusBadRequest, 22},
		{"rejects going over the default limit", testAdminSecret, `{"slugs":["keep"],"apply":true}`, http.StatusConflict, 22},
		{"applies with a higher limit", testAdminSecret, `{"slugs":["keep"],"limit":21,"apply":true}`, http.StatusOK, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db, _ := setupCleanup(t, many...)
			w := call(t, db, tt.secret, tt.body)
			if w.Code != tt.status {
				t.Fatalf("status = %d (%s), want %d", w.Code, w.Body, tt.status)
			}
			if got := live(t, db); got != tt.live {
				t.Fatalf("%d live questions, want %d", got, tt.live)
			}
			if tt.status == http.StatusOK {
				var resp models.QuestionCleanupResponse
				if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
					t.Fatal(err)
				}
				if len(resp.Questions) != 21 || resp.Applied != (tt.live == 1) {
					t.Fatalf("response = %s", w.Body)
				}
			}
		})
	}
}
