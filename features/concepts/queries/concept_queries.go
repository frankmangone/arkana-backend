// Package queries reads and writes the concept tables.
package queries

import (
	"database/sql"
	"encoding/json"

	"arkana/features/concepts/models"
	dbpkg "arkana/shared/db"
)

type ConceptQueries interface {
	Replace(concepts []models.Concept, postIDs map[string]int) error
	List() ([]models.Concept, error)
	WithTx(tx *sql.Tx) ConceptQueries
}

type SQLConceptQueries struct {
	db dbpkg.DBTX
}

func NewSQLConceptQueries(db dbpkg.DBTX) *SQLConceptQueries {
	return &SQLConceptQueries{db: db}
}

func (q *SQLConceptQueries) WithTx(tx *sql.Tx) ConceptQueries {
	return NewSQLConceptQueries(tx)
}

// Replace empties the concept tables and fills them again. Run it inside a
// transaction. postIDs maps every taughtBy path to its posts.id.
func (q *SQLConceptQueries) Replace(concepts []models.Concept, postIDs map[string]int) error {
	for _, statement := range []string{
		"DELETE FROM concept_posts",
		"DELETE FROM concept_requires",
		"DELETE FROM concept_translations",
		"DELETE FROM concepts",
	} {
		if _, err := q.db.Exec(statement); err != nil {
			return err
		}
	}

	// Every concept goes in before any link, so a link never points ahead.
	for _, c := range concepts {
		if _, err := q.db.Exec(
			"INSERT INTO concepts (slug, area, kind_of) VALUES (?, ?, ?)",
			c.Slug, c.Area, c.KindOf,
		); err != nil {
			return err
		}
	}

	for _, c := range concepts {
		for lang, t := range c.Translations {
			aliases, err := json.Marshal(t.Aliases)
			if err != nil {
				return err
			}
			if _, err := q.db.Exec(
				`INSERT INTO concept_translations (concept_slug, lang, title, summary, aliases, body)
				 VALUES (?, ?, ?, ?, ?, ?)`,
				c.Slug, lang, t.Title, t.Summary, string(aliases), t.Body,
			); err != nil {
				return err
			}
		}
		for i, slug := range c.Requires {
			if _, err := q.db.Exec(
				"INSERT INTO concept_requires (concept_slug, requires_slug, position) VALUES (?, ?, ?)",
				c.Slug, slug, i,
			); err != nil {
				return err
			}
		}
		for i, path := range c.TaughtBy {
			if _, err := q.db.Exec(
				"INSERT INTO concept_posts (concept_slug, post_id, position) VALUES (?, ?, ?)",
				c.Slug, postIDs[path], i,
			); err != nil {
				return err
			}
		}
	}

	return nil
}

// List returns every concept ordered by slug. An article deleted since the
// publish is left out of taughtBy.
func (q *SQLConceptQueries) List() ([]models.Concept, error) {
	concepts := []models.Concept{}
	index := map[string]int{}

	err := q.each("SELECT slug, area, kind_of FROM concepts ORDER BY slug", func(rows *sql.Rows) error {
		c := models.Concept{Requires: []string{}, TaughtBy: []string{}, Translations: map[string]models.Translation{}}
		if err := rows.Scan(&c.Slug, &c.Area, &c.KindOf); err != nil {
			return err
		}
		index[c.Slug] = len(concepts)
		concepts = append(concepts, c)
		return nil
	})
	if err != nil {
		return nil, err
	}

	err = q.each("SELECT concept_slug, lang, title, summary, aliases, body FROM concept_translations", func(rows *sql.Rows) error {
		var slug, lang, aliases string
		var t models.Translation
		if err := rows.Scan(&slug, &lang, &t.Title, &t.Summary, &aliases, &t.Body); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(aliases), &t.Aliases); err != nil {
			return err
		}
		concepts[index[slug]].Translations[lang] = t
		return nil
	})
	if err != nil {
		return nil, err
	}

	err = q.each("SELECT concept_slug, requires_slug FROM concept_requires ORDER BY concept_slug, position", func(rows *sql.Rows) error {
		var slug, requires string
		if err := rows.Scan(&slug, &requires); err != nil {
			return err
		}
		c := &concepts[index[slug]]
		c.Requires = append(c.Requires, requires)
		return nil
	})
	if err != nil {
		return nil, err
	}

	err = q.each(`SELECT cp.concept_slug, p.path_identifier
		 FROM concept_posts cp JOIN posts p ON p.id = cp.post_id
		 WHERE NOT EXISTS (SELECT 1 FROM post_contents pc WHERE pc.post_id = p.id)
		    OR EXISTS (SELECT 1 FROM post_contents pc WHERE pc.post_id = p.id AND pc.deleted_at IS NULL)
		 ORDER BY cp.concept_slug, cp.position`, func(rows *sql.Rows) error {
		var slug, path string
		if err := rows.Scan(&slug, &path); err != nil {
			return err
		}
		c := &concepts[index[slug]]
		c.TaughtBy = append(c.TaughtBy, path)
		return nil
	})
	if err != nil {
		return nil, err
	}

	return concepts, nil
}

// each runs query and calls scan for every row.
func (q *SQLConceptQueries) each(query string, scan func(*sql.Rows) error) error {
	rows, err := q.db.Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
