-- +goose Up
ALTER TABLE post_contents ADD COLUMN deleted_at TIMESTAMP;

-- +goose Down
ALTER TABLE post_contents DROP COLUMN deleted_at;
