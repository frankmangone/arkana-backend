package handlers

import (
	"arkana/features/auth/middlewares"
	"arkana/features/posts/services"
	"arkana/shared/httputil"
	"errors"
	"log"
	"net/http"

	"github.com/gorilla/mux"
)

type InfoHandler struct {
	postService *services.PostService
}

func NewInfoHandler(ps *services.PostService) *InfoHandler {
	return &InfoHandler{postService: ps}
}

// GetPostInfo handles GET /api/posts/{path}/info
// The like count is public. liked and read are filled in only for the caller
// identified by a valid Bearer token; guests get false for both.
func (h *InfoHandler) GetPostInfo(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	path := vars["path"]

	userID, _ := middlewares.GetUserIDFromContext(r.Context())

	log.Printf("[PostInfo] Request for path=%q userID=%d", path, userID)

	if path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "missing path parameter")
		return
	}

	info, err := h.postService.GetPostInfo(path, userID)
	if err != nil {
		if errors.Is(err, services.ErrPostNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "post not found")
			return
		}
		log.Printf("[PostInfo] Failed to get post info: %v", err)
		httputil.WriteError(w, http.StatusInternalServerError, "failed to get post info")
		return
	}

	log.Printf("[PostInfo] Success: path=%s, like_count=%d, liked=%v", info.Path, info.LikeCount, info.Liked)

	httputil.WriteJSON(w, http.StatusOK, info)
}
