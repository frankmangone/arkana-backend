// Package models holds the request, response and error types of concepts.
package models

import "strings"

// ConceptPayload is one concept as the content repo sends it: its slug and the
// raw markdown file, frontmatter included, of each language.
type ConceptPayload struct {
	Slug         string            `json:"slug"`
	Translations map[string]string `json:"translations"`
}

type PublishRequest struct {
	Concepts []ConceptPayload `json:"concepts"`
}

type PublishResponse struct {
	Synced int `json:"synced"`
}

type Translation struct {
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Aliases []string `json:"aliases"`
	Body    string   `json:"body"`
}

type Concept struct {
	Slug         string                 `json:"slug"`
	Area         string                 `json:"area"`
	Requires     []string               `json:"requires"`
	KindOf       *string                `json:"kindOf"`
	TaughtBy     []string               `json:"taughtBy"`
	Translations map[string]Translation `json:"translations"`
}

type ListResponse struct {
	Data []Concept `json:"data"`
}

// ValidationError says why a publish was rejected. Its text is written for the
// author of the content, so it is safe to return to the caller.
type ValidationError struct {
	Problems []string
}

func (e ValidationError) Error() string {
	return strings.Join(e.Problems, "; ")
}
