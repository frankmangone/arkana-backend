package queries

import (
	"arkana/features/quizzes/models"
	dbpkg "arkana/shared/db"
	"arkana/shared/idgen"
	"database/sql"
	"encoding/json"
)

type QuestionQueries interface {
	UpsertQuestion(p models.QuestionPayload) (int, error)
	UpsertTranslations(questionID int, translations map[string]models.QuestionTranslationPayload) error
	RelinkTags(questionID int, slugs []string, tagIDs map[string]int) error
	RelinkPosts(questionID int, paths []string, postIDs map[string]int) error
	LiveSlugs() ([]string, error)
	SoftDelete(slug string) error
	WithTx(tx *sql.Tx) QuestionQueries
}

type SQLQuestionQueries struct {
	db dbpkg.DBTX
}

func NewSQLQuestionQueries(db dbpkg.DBTX) *SQLQuestionQueries {
	return &SQLQuestionQueries{db: db}
}

func (q *SQLQuestionQueries) WithTx(tx *sql.Tx) QuestionQueries {
	return NewSQLQuestionQueries(tx)
}

// UpsertQuestion inserts or updates the questions row for one payload,
// generating a fresh uuid only on first insert (an UPDATE via ON
// CONFLICT never touches an existing uuid). Publishing a soft-deleted
// question brings it back.
func (q *SQLQuestionQueries) UpsertQuestion(p models.QuestionPayload) (int, error) {
	var existingID sql.NullInt64
	if err := q.db.QueryRow("SELECT id FROM questions WHERE slug = ?", p.Slug).Scan(&existingID); err != nil && err != sql.ErrNoRows {
		return 0, err
	}

	answerKey := string(p.AnswerKey)
	// NULL for static questions, which also clears the rules of a question
	// that stops being dynamic.
	var dynamicSpec sql.NullString
	if !p.Spec.IsZero() {
		encoded, err := json.Marshal(p.Spec)
		if err != nil {
			return 0, err
		}
		dynamicSpec = sql.NullString{String: string(encoded), Valid: true}
	}
	if existingID.Valid {
		if _, err := q.db.Exec(
			`UPDATE questions SET type = ?, difficulty = ?, answer_key = ?, dynamic = ?, deleted_at = NULL, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
			p.Type, p.Difficulty, answerKey, dynamicSpec, existingID.Int64,
		); err != nil {
			return 0, err
		}
		return int(existingID.Int64), nil
	}

	uuid, err := idgen.NewV4()
	if err != nil {
		return 0, err
	}
	result, err := q.db.Exec(
		`INSERT INTO questions (uuid, slug, type, difficulty, answer_key, dynamic) VALUES (?, ?, ?, ?, ?, ?)`,
		uuid, p.Slug, p.Type, p.Difficulty, answerKey, dynamicSpec,
	)
	if err != nil {
		return 0, err
	}
	id, err := result.LastInsertId()
	return int(id), err
}

// UpsertTranslations add/update-syncs a question's translations.
func (q *SQLQuestionQueries) UpsertTranslations(questionID int, translations map[string]models.QuestionTranslationPayload) error {
	for lang, t := range translations {
		if _, err := q.db.Exec(
			`INSERT INTO question_translations (question_id, lang, prompt, content) VALUES (?, ?, ?, ?)
			 ON CONFLICT(question_id, lang) DO UPDATE SET prompt = excluded.prompt, content = excluded.content`,
			questionID, lang, t.Prompt, string(t.Content),
		); err != nil {
			return err
		}
	}
	return nil
}

// RelinkTags deletes then reinserts this one question's tag pivot rows.
func (q *SQLQuestionQueries) RelinkTags(questionID int, slugs []string, tagIDs map[string]int) error {
	if _, err := q.db.Exec("DELETE FROM question_tags WHERE question_id = ?", questionID); err != nil {
		return err
	}
	for _, slug := range slugs {
		if _, err := q.db.Exec(
			"INSERT INTO question_tags (question_id, tag_id) VALUES (?, ?)",
			questionID, tagIDs[slug],
		); err != nil {
			return err
		}
	}
	return nil
}

// RelinkPosts deletes then reinserts this one question's post pivot rows.
func (q *SQLQuestionQueries) RelinkPosts(questionID int, paths []string, postIDs map[string]int) error {
	if _, err := q.db.Exec("DELETE FROM question_posts WHERE question_id = ?", questionID); err != nil {
		return err
	}
	for _, path := range paths {
		if _, err := q.db.Exec(
			"INSERT INTO question_posts (question_id, post_id) VALUES (?, ?)",
			questionID, postIDs[path],
		); err != nil {
			return err
		}
	}
	return nil
}

// LiveSlugs returns the slug of every question that isn't soft-deleted.
func (q *SQLQuestionQueries) LiveSlugs() ([]string, error) {
	rows, err := q.db.Query("SELECT slug FROM questions WHERE deleted_at IS NULL ORDER BY slug")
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

// SoftDelete takes a question out of future quizzes. Its row and links
// stay, so attempts in progress and reports about it keep working.
func (q *SQLQuestionQueries) SoftDelete(slug string) error {
	_, err := q.db.Exec("UPDATE questions SET deleted_at = CURRENT_TIMESTAMP WHERE slug = ? AND deleted_at IS NULL", slug)
	return err
}
