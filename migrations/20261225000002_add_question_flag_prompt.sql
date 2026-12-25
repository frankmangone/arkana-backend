-- +goose Up
-- The question's text as the reader saw it, which for a dynamic question
-- includes the numbers it was drawn with. NULL for flags sent without it.
ALTER TABLE question_flags ADD COLUMN prompt TEXT;

-- +goose Down
ALTER TABLE question_flags DROP COLUMN prompt;
