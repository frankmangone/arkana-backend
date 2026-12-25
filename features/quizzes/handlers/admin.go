package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"arkana/features/quizzes/models"
	"arkana/features/quizzes/services"
	"arkana/shared/httputil"
)

type AdminQuestionHandler struct {
	service *services.QuestionService
}

func NewAdminQuestionHandler(s *services.QuestionService) *AdminQuestionHandler {
	return &AdminQuestionHandler{service: s}
}

// Publish handles POST /api/admin/questions - upserts a batch of
// questions in one call. Add/update only: Cleanup is what removes them.
func (h *AdminQuestionHandler) Publish(w http.ResponseWriter, r *http.Request) {
	var req models.QuestionPublishRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid request")
		return
	}
	for _, q := range req.Questions {
		if q.Slug == "" || q.Type == "" {
			httputil.WriteError(w, http.StatusBadRequest, "invalid request")
			return
		}
	}

	n, err := h.service.Publish(req.Questions)
	if err != nil {
		if errors.Is(err, services.ErrUnknownPosts) || errors.Is(err, services.ErrUnknownTags) || errors.Is(err, services.ErrUnknownQuestionType) || errors.Is(err, services.ErrInvalidDynamicQuestion) {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, "failed to publish questions")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, models.QuestionPublishResponse{Published: n})
}

// Cleanup handles POST /api/admin/questions/cleanup - soft-deletes the
// live questions that aren't in the request, or only lists them unless
// it sets apply.
func (h *AdminQuestionHandler) Cleanup(w http.ResponseWriter, r *http.Request) {
	var req models.QuestionCleanupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid request")
		return
	}

	removed, err := h.service.Cleanup(req.Slugs, req.Limit, req.Apply)
	switch {
	case errors.Is(err, services.ErrEmptyCleanup):
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, services.ErrCleanupLimit):
		httputil.WriteError(w, http.StatusConflict, err.Error())
	case err != nil:
		httputil.WriteError(w, http.StatusInternalServerError, "failed to clean up questions")
	default:
		httputil.WriteJSON(w, http.StatusOK, models.QuestionCleanupResponse{Applied: req.Apply, Questions: removed})
	}
}
