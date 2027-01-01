package tests

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"arkana/features/concepts"
	"arkana/features/concepts/models"
	"arkana/shared/adminauth"

	"github.com/gorilla/mux"
)

func setupRouter(db *sql.DB) *mux.Router {
	router := mux.NewRouter()
	concepts.Initialize(router, db, adminauth.NewAdminAuthMiddleware(testAdminSecret))
	return router
}

func publish(router *mux.Router, body []byte, sign bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/api/admin/concepts", bytes.NewReader(body))
	if sign {
		timestamp := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(testAdminSecret))
		mac.Write([]byte(timestamp + "."))
		mac.Write(body)
		req.Header.Set("X-Timestamp", timestamp)
		req.Header.Set("X-Signature", hex.EncodeToString(mac.Sum(nil)))
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func requestBody(t *testing.T, payloads ...models.ConceptPayload) []byte {
	t.Helper()
	body, err := json.Marshal(models.PublishRequest{Concepts: payloads})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestPublishConceptsHandler(t *testing.T) {
	cases := []struct {
		name   string
		body   []byte
		sign   bool
		status int
		want   string
	}{
		{"publishes a signed request", requestBody(t, valid("a")), true, http.StatusOK, `{"synced":1}`},
		{"rejects an unsigned request", requestBody(t, valid("a")), false, http.StatusUnauthorized, ""},
		{"says what is wrong", requestBody(t, valid("a", "requires: [x]")), true, http.StatusBadRequest, `a: unknown requires \"x\"`},
		{"rejects a body that is not JSON", []byte("nope"), true, http.StatusBadRequest, "invalid request"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := publish(setupRouter(setupTestDB(t)), tc.body, tc.sign)

			if rec.Code != tc.status {
				t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
			}
			if !strings.Contains(rec.Body.String(), tc.want) {
				t.Errorf("body = %s, want it to contain %s", rec.Body, tc.want)
			}
		})
	}

	t.Run("does not expose internal errors", func(t *testing.T) {
		db := setupTestDB(t)
		if _, err := db.Exec("DROP TABLE concepts"); err != nil {
			t.Fatal(err)
		}

		rec := publish(setupRouter(db), requestBody(t, valid("a")), true)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d", rec.Code)
		}
		if got := strings.TrimSpace(rec.Body.String()); got != `{"error":"failed to publish concepts"}` {
			t.Errorf("body = %s", got)
		}
	})
}
