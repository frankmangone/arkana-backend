// Package services implements the business logic for blog posts. PostService
// handles reading posts and per-user interactions (likes, read status).
// CommentService handles commenting on posts. AdminPostService handles
// admin/CI-driven content publishing (parsing markdown frontmatter, upserting
// post content, and indexing it for search), composing PostService rather
// than duplicating its posts-row logic.
package services

import (
	notifmodels "arkana/features/notifications/models"
	notifservices "arkana/features/notifications/services"
	"arkana/features/posts/models"
	"arkana/features/posts/queries"
	dbpkg "arkana/shared/db"
	"database/sql"
	"errors"
	"time"
)

var ErrPostNotFound = errors.New("post not found")

type PostService struct {
	db            *sql.DB
	queries       queries.PostQueries
	notifications *notifservices.NotificationService
}

// NewPostService constructs a PostService backed by db, using notifications
// to notify post writers when their posts are liked.
func NewPostService(db *sql.DB, notifications *notifservices.NotificationService) *PostService {
	return &PostService{db: db, queries: queries.NewSQLPostQueries(db), notifications: notifications}
}

// GetByPath finds a post by path_identifier.
func (s *PostService) GetByPath(path string) (*models.Post, error) {
	p, err := s.queries.GetByPath(path)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPostNotFound
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

// GetOrCreateByPath finds a post by path_identifier, creating it if it doesn't exist.
func (s *PostService) GetOrCreateByPath(path string) (*models.Post, error) {
	p, err := s.queries.GetByPath(path)
	if err == nil {
		return p, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	id, err := s.queries.InsertPost(path)
	if err != nil {
		return nil, err
	}

	return s.queries.GetByID(int(id))
}

// SetWriterID links postID to writerID, so post_liked/post_commented
// notifications on that post can be routed to the writer's account.
func (s *PostService) SetWriterID(postID int, writerID int64) error {
	return s.queries.SetWriterID(postID, writerID)
}

// MissingPaths returns the subset of paths that have no row in posts or are
// deleted, for publish-time validation by other features.
func (s *PostService) MissingPaths(paths []string) ([]string, error) {
	return s.queries.MissingPaths(paths)
}

// GetIDsByPaths returns a map of path_identifier -> posts.id for every
// path that has a matching row.
func (s *PostService) GetIDsByPaths(paths []string) (map[string]int, error) {
	return s.queries.GetIDsByPaths(paths)
}

// ToggleLike adds or removes a like for the given user on the given post.
// On the unlike->like transition only, it notifies the post's writer (if
// set) as part of the same transaction.
func (s *PostService) ToggleLike(postID, userID int) (bool, int, error) {
	var liked bool
	var likeCount int
	err := dbpkg.Transact(s.db, func(tx *sql.Tx) error {
		qtx := s.queries.WithTx(tx)

		exists, err := qtx.LikeExists(postID, userID)
		if err != nil {
			return err
		}

		if !exists {
			if err := qtx.InsertLike(postID, userID); err != nil {
				return err
			}
			if err := qtx.IncrementLikeCount(postID); err != nil {
				return err
			}
			liked = true

			writerUserID, err := qtx.GetPostWriterUserID(postID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err == nil && writerUserID.Valid {
				if err := s.notifications.Create(tx, int(writerUserID.Int64), userID, notifmodels.TypePostLiked, &postID, nil); err != nil {
					return err
				}
			}
		} else {
			if err := qtx.DeleteLike(postID, userID); err != nil {
				return err
			}
			if err := qtx.DecrementLikeCount(postID); err != nil {
				return err
			}
			liked = false
		}

		count, err := qtx.GetLikeCount(postID)
		if err != nil {
			return err
		}
		likeCount = count
		return nil
	})
	if err != nil {
		return false, 0, err
	}

	return liked, likeCount, nil
}

// toggleFlag sets the flag if the user hasn't set it on the post, clears it
// otherwise, and reports whether it is now set.
func (s *PostService) toggleFlag(postID, userID int, flag models.Flag) (bool, error) {
	var set bool
	err := dbpkg.Transact(s.db, func(tx *sql.Tx) error {
		qtx := s.queries.WithTx(tx)

		exists, err := qtx.FlagExists(postID, userID, flag)
		if err != nil {
			return err
		}

		if !exists {
			if err := qtx.InsertFlag(postID, userID, flag); err != nil {
				return err
			}
			set = true
		} else {
			if err := qtx.DeleteFlag(postID, userID, flag); err != nil {
				return err
			}
			set = false
		}
		return nil
	})
	if err != nil {
		return false, err
	}

	return set, nil
}

// ToggleRead marks a post as read/unread for the given user.
func (s *PostService) ToggleRead(postID, userID int) (bool, error) {
	return s.toggleFlag(postID, userID, models.FlagRead)
}

// GetReadStatuses returns path -> read status for the given user across
// many posts in one query.
func (s *PostService) GetReadStatuses(paths []string, userID int) (map[string]bool, error) {
	return s.queries.GetFlagStatuses(paths, userID, models.FlagRead)
}

// ImportReads marks the given posts as read for the user, at the times the
// client recorded them. Reads the account already has keep their original
// time, paths that are not posts are skipped, and a time in the future counts
// as now. It returns how many reads were new.
func (s *PostService) ImportReads(userID int, reads []models.ReadImport) (int, error) {
	now := time.Now()

	// One read per path, keeping the earliest time if a path repeats.
	earliest := make(map[string]time.Time, len(reads))
	paths := make([]string, 0, len(reads))
	for _, read := range reads {
		at := read.ReadAt
		if at.After(now) {
			at = now
		}
		if existing, seen := earliest[read.Path]; !seen {
			paths = append(paths, read.Path)
			earliest[read.Path] = at
		} else if at.Before(existing) {
			earliest[read.Path] = at
		}
	}

	ids, err := s.queries.GetIDsByPaths(paths)
	if err != nil {
		return 0, err
	}

	imported := 0
	err = dbpkg.Transact(s.db, func(tx *sql.Tx) error {
		qtx := s.queries.WithTx(tx)
		imported = 0
		for _, path := range paths {
			postID, ok := ids[path]
			if !ok {
				continue
			}
			added, err := qtx.InsertFlagIfAbsent(postID, userID, models.FlagRead, earliest[path])
			if err != nil {
				return err
			}
			if added {
				imported++
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return imported, nil
}

// ListRecentReads returns every post the user has marked as read, most
// recently read first.
func (s *PostService) ListRecentReads(userID int) ([]models.FlaggedPost, error) {
	return s.queries.ListFlaggedPaths(userID, models.FlagRead)
}

// ToggleBookmark bookmarks/unbookmarks a post for the given user.
func (s *PostService) ToggleBookmark(postID, userID int) (bool, error) {
	return s.toggleFlag(postID, userID, models.FlagBookmark)
}

// ListBookmarks returns the user's bookmarked posts, most recent first.
func (s *PostService) ListBookmarks(userID int) ([]models.FlaggedPost, error) {
	return s.queries.ListFlaggedPaths(userID, models.FlagBookmark)
}

// GetPostInfo returns post info by path, including whether a specific user
// has liked and read it. If userID is 0, liked and read are always false.
func (s *PostService) GetPostInfo(path string, userID int) (*models.PostInfoResponse, error) {
	postID, likeCount, err := s.queries.GetPostInfo(path)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPostNotFound
	}
	if err != nil {
		return nil, err
	}

	var liked, read bool
	if userID > 0 {
		liked, err = s.queries.UserHasLiked(postID, userID)
		if err != nil {
			return nil, err
		}
		read, err = s.queries.FlagExists(postID, userID, models.FlagRead)
		if err != nil {
			return nil, err
		}
	}

	return &models.PostInfoResponse{
		Path:      path,
		LikeCount: likeCount,
		Liked:     liked,
		Read:      read,
	}, nil
}

// ListContentPage returns one page of post_contents rows, hidden ones
// included, plus the total count, for the admin-authenticated CI content pull.
func (s *PostService) ListContentPage(limit, offset int) ([]models.AdminPostContentItem, int, error) {
	return s.queries.ListContentPage(limit, offset)
}
