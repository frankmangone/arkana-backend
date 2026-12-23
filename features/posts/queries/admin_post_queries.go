package queries

import (
	dbpkg "arkana/shared/db"
	"database/sql"
)

type AdminPostQueries interface {
	UpsertPostContent(postID int, lang, path, rawContent string, title, thumbnail sql.NullString, visible bool) error
	GetPublishedPostID(lang, path string) (int, error)
	HasOtherPublishedLang(postID int, lang string) (bool, error)
	ReadingListSlugs(postPath string) ([]string, error)
	SoftDeletePostContent(lang, path string) error
}

type SQLAdminPostQueries struct {
	db dbpkg.DBTX
}

func NewSQLAdminPostQueries(db dbpkg.DBTX) *SQLAdminPostQueries {
	return &SQLAdminPostQueries{db: db}
}

// UpsertPostContent inserts or updates the post_contents row for one
// (path, lang) pair. Writing a soft deleted row restores it.
func (q *SQLAdminPostQueries) UpsertPostContent(postID int, lang, path, rawContent string, title, thumbnail sql.NullString, visible bool) error {
	_, err := q.db.Exec(
		`INSERT INTO post_contents (post_id, lang, path, content, title, thumbnail, visible)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (lang, path) DO UPDATE SET
		   post_id = excluded.post_id, content = excluded.content,
		   title = excluded.title, thumbnail = excluded.thumbnail,
		   visible = excluded.visible, deleted_at = NULL, updated_at = CURRENT_TIMESTAMP`,
		postID, lang, path, rawContent, title, thumbnail, visible,
	)
	return err
}

// GetPublishedPostID returns the post behind the (lang, path) content row.
// Returns sql.ErrNoRows (unmodified) if there is none or it is deleted.
func (q *SQLAdminPostQueries) GetPublishedPostID(lang, path string) (int, error) {
	var postID int
	err := q.db.QueryRow(
		"SELECT post_id FROM post_contents WHERE lang = ? AND path = ? AND deleted_at IS NULL",
		lang, path,
	).Scan(&postID)
	return postID, err
}

// HasOtherPublishedLang reports whether the post has content in a language
// other than lang that is not deleted.
func (q *SQLAdminPostQueries) HasOtherPublishedLang(postID int, lang string) (bool, error) {
	var found bool
	err := q.db.QueryRow(
		"SELECT EXISTS (SELECT 1 FROM post_contents WHERE post_id = ? AND lang <> ? AND deleted_at IS NULL)",
		postID, lang,
	).Scan(&found)
	return found, err
}

// ReadingListSlugs returns the reading lists with an item pointing at
// postPath.
func (q *SQLAdminPostQueries) ReadingListSlugs(postPath string) ([]string, error) {
	rows, err := q.db.Query(
		`SELECT DISTINCT rl.slug
		 FROM reading_list_items i
		 JOIN reading_list_modules m ON m.id = i.module_id
		 JOIN reading_lists rl ON rl.id = m.reading_list_id
		 WHERE i.post_path = ?
		 ORDER BY rl.slug`,
		postPath,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var slugs []string
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return nil, err
		}
		slugs = append(slugs, slug)
	}

	return slugs, rows.Err()
}

// SoftDeletePostContent marks the (lang, path) content row as deleted.
func (q *SQLAdminPostQueries) SoftDeletePostContent(lang, path string) error {
	_, err := q.db.Exec(
		"UPDATE post_contents SET deleted_at = CURRENT_TIMESTAMP WHERE lang = ? AND path = ?",
		lang, path,
	)
	return err
}
