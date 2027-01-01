package handlers

import (
	"errors"
	"log"
	"net/http"

	"arkana/features/concepts/models"
	"arkana/features/concepts/services"
	"arkana/shared/httputil"
)

type AdminConceptHandler struct {
	service *services.ConceptService
}

func NewAdminConceptHandler(s *services.ConceptService) *AdminConceptHandler {
	return &AdminConceptHandler{service: s}
}

// Publish handles POST /api/admin/concepts - replaces every concept.
func (h *AdminConceptHandler) Publish(w http.ResponseWriter, r *http.Request) {
	var req models.PublishRequest
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	n, err := h.service.Replace(req.Concepts)
	var invalid models.ValidationError
	if errors.As(err, &invalid) {
		httputil.WriteError(w, http.StatusBadRequest, invalid.Error())
		return
	}
	if err != nil {
		log.Printf("publish concepts: %v", err)
		httputil.WriteError(w, http.StatusInternalServerError, "failed to publish concepts")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, models.PublishResponse{Synced: n})
}
