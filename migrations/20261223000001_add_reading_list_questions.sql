-- +goose Up
ALTER TABLE reading_list_translations ADD COLUMN questions TEXT;

-- +goose Down
ALTER TABLE reading_list_translations DROP COLUMN questions;
