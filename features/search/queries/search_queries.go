package queries

import (
	"arkana/features/search/models"
	dbpkg "arkana/shared/db"
	"database/sql"
	"errors"
	"log"
)

type SearchQueries interface {
	LookupThumbnail(lang, path string) string
	TagNames(lang string) ([]models.TagName, error)
}

type SQLSearchQueries struct {
	db dbpkg.DBTX
}

func NewSQLSearchQueries(db dbpkg.DBTX) *SQLSearchQueries {
	return &SQLSearchQueries{db: db}
}

// LookupThumbnail joins back to post_contents by (lang, path) since
// Meilisearch itself doesn't store the thumbnail. post_contents.path
// includes the ".md" extension; callers pass paths without it, so it's
// appended here. A missing row or unset thumbnail just yields "" rather
// than failing the whole search.
func (q *SQLSearchQueries) LookupThumbnail(lang, path string) string {
	var thumbnail sql.NullString

	err := q.db.QueryRow(
		"SELECT thumbnail FROM post_contents WHERE lang = ? AND path = ?",
		lang, path+".md",
	).Scan(&thumbnail)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			log.Printf("[Search] thumbnail lookup failed for lang=%q path=%q: %v", lang, path, err)
		}
		return ""
	}

	return thumbnail.String
}

// TagNames returns every tag that has a display name in lang, ordered by slug.
func (q *SQLSearchQueries) TagNames(lang string) ([]models.TagName, error) {
	rows, err := q.db.Query(
		`SELECT t.slug, tt.name
		 FROM tags t
		 JOIN tag_translations tt ON tt.tag_id = t.id
		 WHERE tt.lang = ?
		 ORDER BY t.slug`,
		lang,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []models.TagName
	for rows.Next() {
		var name models.TagName
		if err := rows.Scan(&name.Slug, &name.Name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}
