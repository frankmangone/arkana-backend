package httputil

import (
	"encoding/json"
	"log"
	"net/http"
)

// DecodeJSON reads the request body into dst. On failure it logs why, writes a
// 400 and returns false, and the handler should return.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		log.Printf("decode %s: %v", r.URL.Path, err)
		WriteError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	return true
}
