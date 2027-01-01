package handlers

import (
	"log"
	"net/http"

	"arkana/features/concepts/models"
	"arkana/features/concepts/services"
	"arkana/shared/httputil"
)

type PublicConceptHandler struct {
	service *services.ConceptService
}

func NewPublicConceptHandler(s *services.ConceptService) *PublicConceptHandler {
	return &PublicConceptHandler{service: s}
}

// List handles GET /api/concepts. Public: the site reads it at build time.
func (h *PublicConceptHandler) List(w http.ResponseWriter, r *http.Request) {
	concepts, err := h.service.List()
	if err != nil {
		log.Printf("list concepts: %v", err)
		httputil.WriteError(w, http.StatusInternalServerError, "failed to list concepts")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, models.ListResponse{Data: concepts})
}
