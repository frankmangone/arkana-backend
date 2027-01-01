package tests

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListConceptsHandler(t *testing.T) {
	get := func(t *testing.T, publishFirst bool) string {
		t.Helper()
		router := setupRouter(setupTestDB(t))
		if publishFirst {
			publish(router, requestBody(t, valid("a")), true)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/concepts", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		return strings.TrimSpace(rec.Body.String())
	}

	t.Run("returns an empty list before anything is published", func(t *testing.T) {
		if got := get(t, false); got != `{"data":[]}` {
			t.Errorf("body = %s", got)
		}
	})

	t.Run("returns concepts with the field names the site reads", func(t *testing.T) {
		want := `{"data":[{"slug":"a","area":"cryptography","requires":[],"kindOf":null,` +
			`"taughtBy":["zk/sigma"],"translations":{"en":{"title":"a","summary":"About a.",` +
			`"aliases":[],"body":"Body text.\n"}}}]}`
		if got := get(t, true); got != want {
			t.Errorf("body = %s\nwant  %s", got, want)
		}
	})
}
