package tests

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"arkana/features/quizzes/models"
	"arkana/features/quizzes/services"
)

const dynamicPath = "cryptography-101/where-to-start"

func dynamicPayload(t *testing.T, raw string) models.QuestionPayload {
	t.Helper()
	var p models.QuestionPayload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

const moduloQuestion = `{
	"slug": "modulo", "type": "range", "difficulty": 1,
	"post_paths": ["cryptography-101/where-to-start"], "tags": [],
	"params": {"a": {"min": 20, "max": 60, "step": 1}, "n": {"values": [6, 7, 8, 9]}},
	"computed": {"q": "floor(a / n)", "r": "a % n"},
	"constraints": ["r != 0"],
	"example": {"a": 23, "n": 7, "q": 3, "r": 2},
	"answer_key": {"correctValues": {"result": {"value": "{{r}}", "tolerance": 0}}},
	"translations": {"en": {
		"prompt": "What is ${{a}} \\bmod {{n}}$?",
		"content": {
			"ranges": [{"id": "result", "label": "Result", "min": 0, "max": 100, "step": 1, "input": "number"}],
			"explanation": "${{a}} = {{q}} \\cdot {{n}} + {{r}}$"
		}
	}}
}`

func publishDynamic(t *testing.T, db *sql.DB, raw string) error {
	t.Helper()
	_, err := services.NewQuestionService(db, &fakePostChecker{}, &fakeTagChecker{}).
		Publish([]models.QuestionPayload{dynamicPayload(t, raw)})
	return err
}

var promptPattern = regexp.MustCompile(`^What is \$(\d+) \\bmod (\d+)\$\?$`)

func readPrompt(t *testing.T, prompt string) (a, n int) {
	t.Helper()
	m := promptPattern.FindStringSubmatch(prompt)
	if m == nil {
		t.Fatalf("unexpected prompt %q", prompt)
	}
	a, _ = strconv.Atoi(m[1])
	n, _ = strconv.Atoi(m[2])
	return a, n
}

func TestDynamicQuestionAttempt(t *testing.T) {
	db := setupTestDB(t)
	insertTestModule(t, db, "crypto", "basics", "start", dynamicPath)
	insertTestPost(t, db, dynamicPath)
	if err := publishDynamic(t, db, moduloQuestion); err != nil {
		t.Fatal(err)
	}
	svc := services.NewQuizSessionService(db, setupTestRedis(t))

	prompts := map[string]bool{}
	for i := range 40 {
		userID := insertTestUser(t, db, fmt.Sprintf("learner%d@example.com", i))
		attempt, _, err := svc.Start(userID, "crypto", "basics")
		if err != nil {
			t.Fatal(err)
		}
		question, _, _, _, err := svc.Next(userID, attempt, "en")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(question.Content), "explanation") {
			t.Fatal("the explanation was sent along with the question")
		}
		prompts[question.Prompt] = true

		// Coming back resumes the same attempt, with the same numbers.
		resumed, _, err := svc.Start(userID, "crypto", "basics")
		if err != nil || resumed != attempt {
			t.Fatalf("resumed %s (%v), want %s", resumed, err, attempt)
		}
		again, _, _, _, err := svc.Next(userID, attempt, "en")
		if err != nil {
			t.Fatal(err)
		}
		if again.Prompt != question.Prompt {
			t.Fatalf("the question changed from %q to %q", question.Prompt, again.Prompt)
		}

		// The answer is graded against the numbers that were shown.
		a, n := readPrompt(t, question.Prompt)
		answer, skipped := a%n, false
		switch i % 3 {
		case 1:
			answer++
		case 2:
			skipped = true
		}
		response := json.RawMessage(fmt.Sprintf(`{"values":{"result":%d}}`, answer))
		result, err := svc.Answer(userID, attempt, question.UUID, response, skipped, "en")
		if err != nil {
			t.Fatal(err)
		}
		if result.Correct != (i%3 == 0) {
			t.Fatalf("%q answered with %d: correct = %v", question.Prompt, answer, result.Correct)
		}
		if i%3 != 0 {
			want := fmt.Sprintf(`$%d = %d \cdot %d + %d$`, a, a/n, n, a%n)
			if result.Explanation == nil || *result.Explanation != want {
				t.Fatalf("explanation = %v, want %q", result.Explanation, want)
			}
			if reveal := fmt.Sprintf(`{"correctValues":{"result":{"value":%d,"tolerance":0}}}`, a%n); string(result.CorrectReveal) != reveal {
				t.Fatalf("reveal = %s, want %s", result.CorrectReveal, reveal)
			}
		}
	}
	if len(prompts) < 10 {
		t.Fatalf("only %d different questions in 40 attempts", len(prompts))
	}
}

func TestDynamicQuestionRepublishedDuringAttempt(t *testing.T) {
	db := setupTestDB(t)
	insertTestModule(t, db, "crypto", "basics", "start", dynamicPath)
	insertTestPost(t, db, dynamicPath)
	static := `{"slug": "modulo", "type": "range", "difficulty": 1, "post_paths": ["cryptography-101/where-to-start"],
		"answer_key": {"correctValues": {"result": {"value": 5, "tolerance": 0}}},
		"translations": {"en": {"prompt": "Static", "content": {"ranges": [], "explanation": "Old"}}}}`
	if err := publishDynamic(t, db, static); err != nil {
		t.Fatal(err)
	}
	svc := services.NewQuizSessionService(db, setupTestRedis(t))
	userID := insertTestUser(t, db, "learner@example.com")
	attempt, _, err := svc.Start(userID, "crypto", "basics")
	if err != nil {
		t.Fatal(err)
	}

	// It becomes dynamic: the attempt has no numbers, so it uses the example.
	if err := publishDynamic(t, db, moduloQuestion); err != nil {
		t.Fatal(err)
	}
	question, _, _, _, err := svc.Next(userID, attempt, "en")
	if err != nil {
		t.Fatal(err)
	}
	if want := `What is $23 \bmod 7$?`; question.Prompt != want {
		t.Fatalf("prompt = %q, want %q", question.Prompt, want)
	}
	result, err := svc.Answer(userID, attempt, question.UUID, json.RawMessage(`{"values":{"result":2}}`), false, "en")
	if err != nil || !result.Correct {
		t.Fatalf("result = %+v, err = %v", result, err)
	}

	// And static again, which clears the rules.
	if err := publishDynamic(t, db, static); err != nil {
		t.Fatal(err)
	}
	var stored sql.NullString
	if err := db.QueryRow("SELECT dynamic FROM questions WHERE slug = 'modulo'").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored.Valid {
		t.Fatalf("dynamic = %q, want NULL", stored.String)
	}
}

// Publishing only tries some combinations, so a broken one can slip
// through. Here, every draw fails except the example.
func TestDynamicQuestionThatCannotBeDrawn(t *testing.T) {
	db := setupTestDB(t)
	insertTestModule(t, db, "crypto", "basics", "start", dynamicPath)
	insertTestPost(t, db, dynamicPath)
	if err := publishDynamic(t, db, moduloQuestion); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE questions SET dynamic = ?`, `{
		"params": {"a": {"min": 23, "max": 900000023, "step": 1}, "n": {"values": [7]}},
		"computed": {"q": "floor(a / n)", "r": "1 / max(0, 24 - a) + 1"},
		"example": {"a": 23, "n": 7, "q": 3, "r": 2}
	}`); err != nil {
		t.Fatal(err)
	}

	svc := services.NewQuizSessionService(db, setupTestRedis(t))
	userID := insertTestUser(t, db, "learner@example.com")
	attempt, _, err := svc.Start(userID, "crypto", "basics")
	if err != nil {
		t.Fatal(err)
	}
	question, _, _, _, err := svc.Next(userID, attempt, "en")
	if err != nil {
		t.Fatal(err)
	}
	if want := `What is $23 \bmod 7$?`; question.Prompt != want {
		t.Fatalf("prompt = %q, want %q", question.Prompt, want)
	}
}

func TestPublishRejectsBrokenDynamicQuestions(t *testing.T) {
	replace := func(pairs ...string) string {
		for i := 0; i < len(pairs); i += 2 {
			if !strings.Contains(moduloQuestion, pairs[i]) {
				t.Fatalf("%q isn't in the question", pairs[i])
			}
		}
		return strings.NewReplacer(pairs...).Replace(moduloQuestion)
	}
	choice := func(options string) string {
		return `{"slug": "choice", "type": "single_choice", "difficulty": 1,
			"params": {"a": {"min": 1, "max": 5, "step": 1}}, "computed": {"b": "a * 2", "c": "a + 3"},
			"example": {"a": 1, "b": 2, "c": 4}, "answer_key": {"correctOptionIds": ["a"]},
			"translations": {"en": {"prompt": "Double {{a}}?", "content": {"options": ` + options + `}}}}`
	}
	blank := `{"slug": "blank", "type": "fill_blank", "difficulty": 1, "params": {"%s": {"values": [1, 2]}}, "example": {"%s": 1},
		"answer_key": {"correctWords": {"blank1": "{{%s}}"}},
		"translations": {"en": {"prompt": "Fill", "content": {"template": "It's {{blank1}}", "wordBank": ["{{%s}}", "x"]}}}}`

	for name, tc := range map[string]struct{ question, want string }{
		"valid question":        {moduloQuestion, ""},
		"undeclared name":       {replace("What is ${{a}}", "What is ${{z}}"), "{{z}}"},
		"undeclared in key":     {replace(`"{{r}}"`, `"{{z}}"`), "{{z}}"},
		"wrong example":         {replace(`"r": 2`, `"r": 3`), "formula gives 2"},
		"slider can't reach it": {replace(`"max": 100`, `"max": 4`, `, "input": "number"`, ``), "slider"},
		"slider can reach it":   {replace(`, "input": "number"`, ``), ""},
		"text as a number":      {replace(`"{{r}}"`, `"about {{r}}"`), "answer key"},
		"repeated options":      {choice(`[{"id": "a", "label": "{{b}}"}, {"id": "b", "label": "{{c}}"}]`), `"6" appears twice`},
		"different options":     {choice(`[{"id": "a", "label": "{{b}}"}, {"id": "b", "label": "-{{c}}"}]`), ""},
		"blanks are not values": {strings.ReplaceAll(blank, "%s", "a"), ""},
		"blank and value clash": {strings.ReplaceAll(blank, "%s", "blank1"), "both a blank and a value"},
		"rules without params":  {`{"slug": "x", "type": "range", "computed": {"r": "1"}, "answer_key": {}}`, "params is required"},
	} {
		t.Run(name, func(t *testing.T) {
			db := setupTestDB(t)
			err := publishDynamic(t, db, tc.question)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if !errors.Is(err, services.ErrInvalidDynamicQuestion) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			var count int
			if err := db.QueryRow("SELECT COUNT(*) FROM questions").Scan(&count); err != nil || count != 0 {
				t.Fatalf("%d questions were stored (%v)", count, err)
			}
		})
	}
}

func TestAdminPublishReportsDynamicErrors(t *testing.T) {
	router := setupQuizRouter(t, setupTestDB(t))
	body := []byte(`{"questions": [` + strings.Replace(moduloQuestion, `"r": 2`, `"r": 3`, 1) + `]}`)
	req := httptest.NewRequest("POST", "/api/admin/questions", bytes.NewReader(body))
	for k, v := range signAdminRequest(testAdminSecret, body) {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "formula gives 2") {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
}
