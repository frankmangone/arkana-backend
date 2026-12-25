package services

import (
	"arkana/features/quizzes/dynamic"
	"arkana/features/quizzes/models"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
)

// ErrInvalidDynamicQuestion means a dynamic question's rules are broken,
// or that some of the numbers they allow would give a broken question.
var ErrInvalidDynamicQuestion = errors.New("invalid dynamic question")

// checkDynamicQuestion fuzzes a dynamic question at publish time, to catch
// numbers that would break it before they reach a reader.
func checkDynamicQuestion(p models.QuestionPayload) error {
	if p.Spec.IsZero() {
		return nil
	}
	fail := func(err error) error {
		return fmt.Errorf("%w: %s: %w", ErrInvalidDynamicQuestion, p.Slug, err)
	}

	question, err := dynamic.Compile(p.Spec)
	if err != nil {
		return fail(err)
	}
	if err := checkPlaceholders(p, question.Names()); err != nil {
		return fail(err)
	}
	err = question.Check(func(values dynamic.Values) error {
		answerKey, err := dynamic.RenderJSON(p.AnswerKey, values)
		if err != nil {
			return err
		}
		// Grading an empty response proves that the key has the right shape.
		if _, _, err := grade(p.Type, answerKey, json.RawMessage(`{}`)); err != nil {
			return fmt.Errorf("answer key: %w", err)
		}
		for lang, translation := range p.Translations {
			content, err := dynamic.RenderJSON(translation.Content, values)
			if err != nil {
				return err
			}
			if err := checkRendered(p.Type, content, answerKey); err != nil {
				return fmt.Errorf("%s: %w", lang, err)
			}
		}
		return nil
	})
	if err != nil {
		return fail(err)
	}
	return nil
}

// checkPlaceholders rejects placeholders that nothing would fill in. The
// blanks of a fill_blank question share the syntax, so they're allowed.
func checkPlaceholders(p models.QuestionPayload, names []string) error {
	var key fillBlankKey
	if p.Type == "fill_blank" {
		if err := json.Unmarshal(p.AnswerKey, &key); err != nil {
			return err
		}
	}
	for _, name := range names {
		if _, ok := key.CorrectWords[name]; ok {
			return fmt.Errorf("%s is both a blank and a value", name)
		}
	}

	texts := []string{string(p.AnswerKey)}
	for _, translation := range p.Translations {
		texts = append(texts, translation.Prompt, string(translation.Content))
	}
	for _, text := range texts {
		for _, name := range dynamic.Placeholders(text) {
			if _, isBlank := key.CorrectWords[name]; !isBlank && !slices.Contains(names, name) {
				return fmt.Errorf("{{%s}} is not a param or a computed value", name)
			}
		}
	}
	return nil
}

type renderedLabel struct {
	Label string `json:"label"`
}

// checkRendered looks for problems that only some numbers cause: two
// options that end up being the same, or a slider that can't reach the
// answer.
func checkRendered(qType string, content, answerKey json.RawMessage) error {
	var parsed struct {
		Options []renderedLabel `json:"options"`
		Left    []renderedLabel `json:"left"`
		Right   []renderedLabel `json:"right"`
		Items   []renderedLabel `json:"items"`
		Steps   []renderedLabel `json:"steps"`
		Ranges  []struct {
			ID    string  `json:"id"`
			Min   float64 `json:"min"`
			Max   float64 `json:"max"`
			Input string  `json:"input"`
		} `json:"ranges"`
	}
	if err := json.Unmarshal(content, &parsed); err != nil {
		return err
	}
	for _, group := range [][]renderedLabel{parsed.Options, parsed.Left, parsed.Right, parsed.Items, parsed.Steps} {
		seen := map[string]bool{}
		for _, item := range group {
			if seen[item.Label] {
				return fmt.Errorf("%q appears twice", item.Label)
			}
			seen[item.Label] = true
		}
	}

	if qType != "range" {
		return nil
	}
	var key rangeKey
	if err := json.Unmarshal(answerKey, &key); err != nil {
		return err
	}
	for _, r := range parsed.Ranges {
		want, ok := key.CorrectValues[r.ID]
		if !ok || r.Input == "number" {
			continue
		}
		if want.Value < r.Min || want.Value > r.Max {
			return fmt.Errorf("the slider for %s goes from %v to %v, but the answer is %v", r.ID, r.Min, r.Max, want.Value)
		}
	}
	return nil
}

// compileStored rebuilds a dynamic question from questions.dynamic. It
// returns nil for a static one.
func compileStored(stored string) (*dynamic.Question, error) {
	if stored == "" {
		return nil, nil
	}
	var spec dynamic.Spec
	if err := json.Unmarshal([]byte(stored), &spec); err != nil {
		return nil, err
	}
	return dynamic.Compile(spec)
}

// drawValues picks the numbers of every dynamic question in an attempt,
// keyed by question id. Publishing only tries some combinations, so if a
// draw fails, the question uses its example: one bad question must never
// stop the whole quiz from starting.
func drawValues(questions []models.Question) (map[int]dynamic.Values, error) {
	var drawn map[int]dynamic.Values
	for _, q := range questions {
		question, err := compileStored(q.Dynamic)
		if err != nil {
			return nil, err
		}
		if question == nil {
			continue
		}
		values, err := question.Draw()
		if err != nil {
			log.Printf("quizzes: drawing values for question %d, using its example: %v", q.ID, err)
			values = question.Example()
		}
		if drawn == nil {
			drawn = map[int]dynamic.Values{}
		}
		drawn[q.ID] = values
	}
	return drawn, nil
}

// attemptValues returns the numbers this attempt uses for a question, or
// nil if it's a static one.
func (s *QuizSessionService) attemptValues(attemptUUID string, questionID int) (dynamic.Values, error) {
	stored, err := s.queries.QuestionDynamic(questionID)
	if err != nil {
		return nil, err
	}
	question, err := compileStored(stored)
	if err != nil || question == nil {
		return nil, err
	}
	values, err := s.queries.DrawnValues(attemptUUID, questionID)
	if err != nil {
		return nil, err
	}
	return question.Resolve(values), nil
}

// renderJSON leaves static questions exactly as they're stored.
func renderJSON(raw string, values dynamic.Values) (json.RawMessage, error) {
	if values == nil {
		return json.RawMessage(raw), nil
	}
	return dynamic.RenderJSON([]byte(raw), values)
}
