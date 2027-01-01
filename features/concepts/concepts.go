// Package concepts is the graph of short concept pages and the links between them.
package concepts

import (
	"arkana/features/concepts/handlers"
	"arkana/features/concepts/services"
	"arkana/shared/adminauth"
	"database/sql"

	"github.com/gorilla/mux"
)

func Initialize(router *mux.Router, db *sql.DB, adminAuth *adminauth.AdminAuthMiddleware) {
	svc := services.NewConceptService(db)
	handlers.RegisterRoutes(router, svc, adminAuth)
}
