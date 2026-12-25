package models

import (
	"arkana/features/quizzes/dynamic"
	"encoding/json"
)

type QuestionTranslationPayload struct {
	Prompt  string          `json:"prompt"`
	Content json.RawMessage `json:"content"`
}

type QuestionPayload struct {
	Slug         string                                `json:"slug"`
	Type         string                                `json:"type"`
	Difficulty   int                                   `json:"difficulty"`
	PostPaths    []string                              `json:"post_paths"`
	Tags         []string                              `json:"tags"`
	AnswerKey    json.RawMessage                       `json:"answer_key"`
	Translations map[string]QuestionTranslationPayload `json:"translations"`
	// Spec makes the question a dynamic one: its numbers are drawn for
	// every attempt. Empty for static questions.
	dynamic.Spec
}

type QuestionPublishRequest struct {
	Questions []QuestionPayload `json:"questions"`
}

type QuestionPublishResponse struct {
	Published int `json:"published"`
}

// QuestionCleanupRequest carries the slug of every question that should
// stay live. Without Apply, nothing changes: the response is a preview.
type QuestionCleanupRequest struct {
	Slugs []string `json:"slugs"`
	Limit int      `json:"limit"`
	Apply bool     `json:"apply"`
}

// QuestionCleanupResponse lists the live questions missing from the
// request. Applied tells whether they were soft-deleted.
type QuestionCleanupResponse struct {
	Applied   bool     `json:"applied"`
	Questions []string `json:"questions"`
}

type StartAttemptResponse struct {
	AttemptID      string `json:"attemptId"`
	TotalQuestions int    `json:"totalQuestions"`
}

type AvailabilityResponse struct {
	Available bool     `json:"available"`
	Languages []string `json:"languages"`
}

type QuestionDTO struct {
	UUID       string          `json:"uuid"`
	Type       string          `json:"type"`
	Difficulty int             `json:"difficulty"`
	Prompt     string          `json:"prompt"`
	Content    json.RawMessage `json:"content"`
}

type NextQuestionResponse struct {
	Question       *QuestionDTO `json:"question"`
	Position       int          `json:"position"`
	TotalQuestions int          `json:"totalQuestions"`
	Done           bool         `json:"done"`
}

type AnswerRequest struct {
	QuestionID string          `json:"questionId"`
	Response   json.RawMessage `json:"response,omitempty"`
	Skipped    bool            `json:"skipped,omitempty"`
}

type ReinforcementDTO struct {
	PostPaths []string `json:"postPaths"`
}

type AnswerResponse struct {
	Correct       bool              `json:"correct"`
	Skipped       bool              `json:"skipped"`
	CorrectReveal json.RawMessage   `json:"correctReveal,omitempty"`
	Explanation   *string           `json:"explanation,omitempty"`
	Reinforcement *ReinforcementDTO `json:"reinforcement,omitempty"`
	AttemptDone   bool              `json:"attemptDone"`
}

type CompleteAttemptResponse struct {
	Score           int      `json:"score"`
	Passed          bool     `json:"passed"`
	ReviewPostPaths []string `json:"reviewPostPaths"`
}

// Question is the internal domain representation shared by the selector
// and QuizSessionService - distinct from QuestionDTO (the public wire
// shape).
type Question struct {
	ID         int
	UUID       string
	Type       string
	Difficulty int
	AnswerKey  json.RawMessage
	Dynamic    string // questions.dynamic, empty for static questions
}

type AnsweredQuestion struct {
	QuestionID int
	Correct    bool
}
