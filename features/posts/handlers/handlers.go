package handlers

import (
	"arkana/features/auth/middlewares"
	"arkana/features/posts/services"
	"arkana/shared/adminauth"
	"net/http"

	"github.com/gorilla/mux"
)

func RegisterRoutes(router *mux.Router, ps *services.PostService, cs *services.CommentService, adminSvc *services.AdminPostService, auth *middlewares.AuthMiddleware, adminAuth *adminauth.AdminAuthMiddleware) {
	likeHandler := NewLikeHandler(ps)
	commentHandler := NewCommentHandler(ps, cs)
	infoHandler := NewInfoHandler(ps)
	readHandler := NewReadHandler(ps)
	bookmarkHandler := NewBookmarkHandler(ps)
	adminHandler := NewAdminPostHandler(adminSvc, ps)

	router.Handle("/api/posts/{path:.*}/info", auth.OptionalAuth(http.HandlerFunc(infoHandler.GetPostInfo))).Methods("GET", "OPTIONS")
	router.Handle("/api/posts/{path:.*}/like", auth.RequireAuth(http.HandlerFunc(likeHandler.ToggleLike))).Methods("POST", "OPTIONS")
	router.Handle("/api/posts/reads", auth.RequireAuth(http.HandlerFunc(readHandler.GetReadStatuses))).Methods("GET", "OPTIONS")
	router.Handle("/api/posts/reads/import", auth.RequireAuth(http.HandlerFunc(readHandler.ImportReads))).Methods("POST", "OPTIONS")
	router.Handle("/api/posts/reads/recent", auth.RequireAuth(http.HandlerFunc(readHandler.ListRecentReads))).Methods("GET", "OPTIONS")
	router.Handle("/api/posts/bookmarks", auth.RequireAuth(http.HandlerFunc(bookmarkHandler.ListBookmarks))).Methods("GET", "OPTIONS")
	router.Handle("/api/posts/{path:.*}/bookmark", auth.RequireAuth(http.HandlerFunc(bookmarkHandler.ToggleBookmark))).Methods("POST", "OPTIONS")
	router.Handle("/api/posts/{path:.*}/read", auth.RequireAuth(http.HandlerFunc(readHandler.ToggleRead))).Methods("POST", "OPTIONS")
	router.HandleFunc("/api/posts/{path:.*}/comments", commentHandler.GetComments).Methods("GET", "OPTIONS")
	router.Handle("/api/posts/{path:.*}/comments", auth.RequireAuth(http.HandlerFunc(commentHandler.CreateComment))).Methods("POST", "OPTIONS")
	router.Handle("/api/admin/posts", adminAuth.RequireHMAC(http.HandlerFunc(adminHandler.Publish))).Methods("POST", "OPTIONS")
	router.Handle("/api/admin/posts", adminAuth.RequireHMAC(http.HandlerFunc(adminHandler.ListContent))).Methods("GET", "OPTIONS")
	router.Handle("/api/admin/posts", adminAuth.RequireHMAC(http.HandlerFunc(adminHandler.Delete))).Methods("DELETE", "OPTIONS")
}
