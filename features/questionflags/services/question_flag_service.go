package services

import (
	"database/sql"
	"errors"

	"arkana/features/questionflags/models"
	"arkana/features/questionflags/queries"
)

// MaxFlagReasonLength is the maximum allowed length for a flag's reason.
const MaxFlagReasonLength = 1000

// MaxFlagPromptLength is where a flag's prompt gets cut off. It's context
// the site attaches on its own, so a long one never blocks the report.
const MaxFlagPromptLength = 5000

var (
	ErrQuestionNotFound = errors.New("question not found")
	ErrReasonTooLong    = errors.New("reason exceeds maximum length")
)

type QuestionFlagService struct {
	db      *sql.DB
	queries queries.QuestionFlagQueries
}

func NewQuestionFlagService(db *sql.DB) *QuestionFlagService {
	return &QuestionFlagService{db: db, queries: queries.NewSQLQuestionFlagQueries(db)}
}

// Create records userID's feedback on the question identified by
// questionUUID. A second flag from the same user on the same question
// overwrites the first rather than creating a duplicate. prompt is the
// question's text as the user saw it, or empty if it wasn't sent.
func (s *QuestionFlagService) Create(questionUUID string, userID int, reason, prompt string) (*models.QuestionFlag, error) {
	if len(reason) > MaxFlagReasonLength {
		return nil, ErrReasonTooLong
	}

	questionID, err := s.queries.ResolveQuestionID(questionUUID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrQuestionNotFound
	}
	if err != nil {
		return nil, err
	}

	if runes := []rune(prompt); len(runes) > MaxFlagPromptLength {
		prompt = string(runes[:MaxFlagPromptLength])
	}
	return s.queries.Upsert(questionID, userID, reason, prompt)
}

// List returns every flag, newest first.
func (s *QuestionFlagService) List() ([]models.QuestionFlag, error) {
	return s.queries.List()
}

// DeleteAll removes every flag, returning how many were removed.
func (s *QuestionFlagService) DeleteAll() (int64, error) {
	return s.queries.DeleteAll()
}

// Delete removes a single flag by id, returning how many were removed.
func (s *QuestionFlagService) Delete(id int) (int64, error) {
	return s.queries.Delete(id)
}
