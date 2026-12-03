package handlers

import (
	"arkana/features/auth/middlewares"
	"arkana/features/posts/models"
	"arkana/features/posts/services"
	"arkana/shared/httputil"
	"errors"
	"log"
	"net/http"

	"github.com/gorilla/mux"
)

type BookmarkHandler struct {
	postService *services.PostService
}

func NewBookmarkHandler(ps *services.PostService) *BookmarkHandler {
	return &BookmarkHandler{postService: ps}
}

// ToggleBookmark handles POST /api/posts/{path}/bookmark
func (h *BookmarkHandler) ToggleBookmark(w http.ResponseWriter, r *http.Request) {
	userID, ok := middlewares.GetUserIDFromContext(r.Context())
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	path := mux.Vars(r)["path"]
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
		log.Printf("[Bookmark] Failed to resolve post for path %s: %v", path, err)
		httputil.WriteError(w, http.StatusInternalServerError, "failed to resolve post")
		return
	}

	bookmarked, err := h.postService.ToggleBookmark(post.ID, userID)
	if err != nil {
		log.Printf("[Bookmark] Failed to toggle bookmark for post %d, user %d: %v", post.ID, userID, err)
		httputil.WriteError(w, http.StatusInternalServerError, "failed to toggle bookmark")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, models.ToggleBookmarkResponse{Bookmarked: bookmarked})
}

// ListBookmarks handles GET /api/posts/bookmarks
// Returns the authenticated user's bookmarked post paths, newest first.
func (h *BookmarkHandler) ListBookmarks(w http.ResponseWriter, r *http.Request) {
	userID, ok := middlewares.GetUserIDFromContext(r.Context())
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	items, err := h.postService.ListBookmarks(userID)
	if err != nil {
		log.Printf("[Bookmark] Failed to list bookmarks for user %d: %v", userID, err)
		httputil.WriteError(w, http.StatusInternalServerError, "failed to list bookmarks")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, items)
}
