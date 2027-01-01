// Package handlers serves the concept endpoints.
package handlers

import (
	"net/http"

	"arkana/features/concepts/services"
	"arkana/shared/adminauth"

	"github.com/gorilla/mux"
)

func RegisterRoutes(router *mux.Router, svc *services.ConceptService, adminAuth *adminauth.AdminAuthMiddleware) {
	adminHandler := NewAdminConceptHandler(svc)
	publicHandler := NewPublicConceptHandler(svc)

	router.HandleFunc("/api/concepts", publicHandler.List).Methods("GET", "OPTIONS")
	router.Handle("/api/admin/concepts", adminAuth.RequireHMAC(http.HandlerFunc(adminHandler.Publish))).Methods("POST", "OPTIONS")
}
