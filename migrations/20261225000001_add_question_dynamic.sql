-- +goose Up
-- Rules for drawing a question's numbers per attempt (see
-- features/quizzes/dynamic). NULL for ordinary, static questions.
ALTER TABLE questions ADD COLUMN dynamic TEXT;

-- +goose Down
ALTER TABLE questions DROP COLUMN dynamic;
