package httputil_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"arkana/shared/httputil"
)

func TestDecodeJSON(t *testing.T) {
	decode := func(body string) (bool, string, *httptest.ResponseRecorder) {
		var dst struct{ Name string }
		rec := httptest.NewRecorder()
		ok := httputil.DecodeJSON(rec, httptest.NewRequest("POST", "/", strings.NewReader(body)), &dst)
		return ok, dst.Name, rec
	}

	t.Run("fills dst and writes nothing", func(t *testing.T) {
		ok, name, rec := decode(`{"name":"ada"}`)
		if !ok || name != "ada" || rec.Body.Len() != 0 {
			t.Errorf("ok = %v, name = %q, body = %q", ok, name, rec.Body)
		}
	})

	for label, body := range map[string]string{"not JSON": "nope", "empty": "", "wrong type": `{"name":1}`} {
		t.Run("answers 400 to a body that is "+label, func(t *testing.T) {
			ok, _, rec := decode(body)
			got := strings.TrimSpace(rec.Body.String())
			if ok || rec.Code != http.StatusBadRequest || got != `{"error":"invalid request"}` {
				t.Errorf("ok = %v, status = %d, body = %s", ok, rec.Code, got)
			}
		})
	}
}
