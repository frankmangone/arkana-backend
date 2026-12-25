-- +goose Up
-- Set when a question is removed from the content repo (see
-- QuestionService.Cleanup). Publishing it again clears it.
ALTER TABLE questions ADD COLUMN deleted_at TIMESTAMP;

-- +goose Down
ALTER TABLE questions DROP COLUMN deleted_at;
