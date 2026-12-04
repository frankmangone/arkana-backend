package handlers

import (
	"arkana/features/auth/middlewares"
	"arkana/features/posts/models"
	"arkana/features/posts/services"
	"arkana/shared/httputil"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gorilla/mux"
)

type ReadHandler struct {
	postService *services.PostService
}

func NewReadHandler(ps *services.PostService) *ReadHandler {
	return &ReadHandler{postService: ps}
}

// ToggleRead handles POST /api/posts/{path}/read
func (h *ReadHandler) ToggleRead(w http.ResponseWriter, r *http.Request) {
	userID, ok := middlewares.GetUserIDFromContext(r.Context())
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	vars := mux.Vars(r)
	path := vars["path"]
	if path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "missing path in URL")
		return
	}

	post, err := h.postService.GetOrCreateByPath(path)
	if err != nil {
		if errors.Is(err, services.ErrPostNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "post not found")
			return
		}
		log.Printf("[Read] Failed to resolve post for path %s: %v", path, err)
		httputil.WriteError(w, http.StatusInternalServerError, "failed to resolve post")
		return
	}

	read, err := h.postService.ToggleRead(post.ID, userID)
	if err != nil {
		log.Printf("[Read] Failed to toggle read for post %d, user %d: %v", post.ID, userID, err)
		httputil.WriteError(w, http.StatusInternalServerError, "failed to toggle read")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, models.ToggleReadResponse{Read: read})
}

// GetReadStatuses handles GET /api/posts/reads?paths=a&paths=b&...
// Returns a flat JSON object of path -> read bool for the authenticated user.
// Pure read, no side effects — does not mark anything as read.
func (h *ReadHandler) GetReadStatuses(w http.ResponseWriter, r *http.Request) {
	userID, ok := middlewares.GetUserIDFromContext(r.Context())
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	paths := r.URL.Query()["paths"]

	statuses, err := h.postService.GetReadStatuses(paths, userID)
	if err != nil {
		log.Printf("[Read] Failed to get read statuses for user %d: %v", userID, err)
		httputil.WriteError(w, http.StatusInternalServerError, "failed to get read statuses")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, statuses)
}

// ListRecentReads handles GET /api/posts/reads/recent
// Returns the authenticated user's read post paths with when each was marked
// read, newest first.
func (h *ReadHandler) ListRecentReads(w http.ResponseWriter, r *http.Request) {
	userID, ok := middlewares.GetUserIDFromContext(r.Context())
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	items, err := h.postService.ListRecentReads(userID)
	if err != nil {
		log.Printf("[Read] Failed to list recent reads for user %d: %v", userID, err)
		httputil.WriteError(w, http.StatusInternalServerError, "failed to list recent reads")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, items)
}

const (
	maxImportReads     = 500
	maxImportPathBytes = 255
	maxImportBodyBytes = 128 << 10
)

// ImportReads handles POST /api/posts/reads/import
// Records reads a visitor made before signing in. Idempotent: reads the
// account already has are left alone, so a retry never double counts.
func (h *ReadHandler) ImportReads(w http.ResponseWriter, r *http.Request) {
	userID, ok := middlewares.GetUserIDFromContext(r.Context())
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxImportBodyBytes)
	var req models.ImportReadsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(req.Reads) > maxImportReads {
		httputil.WriteError(w, http.StatusBadRequest, "too many reads")
		return
	}

	now := time.Now()
	reads := make([]models.ReadImport, 0, len(req.Reads))
	for _, item := range req.Reads {
		if item.Path == "" || len(item.Path) > maxImportPathBytes {
			httputil.WriteError(w, http.StatusBadRequest, "invalid path")
			return
		}
		readAt := now
		if item.ReadAt != "" {
			parsed, err := time.Parse(time.RFC3339, item.ReadAt)
			if err != nil {
				httputil.WriteError(w, http.StatusBadRequest, "invalid read_at")
				return
			}
			readAt = parsed
		}
		reads = append(reads, models.ReadImport{Path: item.Path, ReadAt: readAt})
	}

	imported, err := h.postService.ImportReads(userID, reads)
	if err != nil {
		log.Printf("[Read] Failed to import reads for user %d: %v", userID, err)
		httputil.WriteError(w, http.StatusInternalServerError, "failed to import reads")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, models.ImportReadsResponse{Imported: imported})
}
