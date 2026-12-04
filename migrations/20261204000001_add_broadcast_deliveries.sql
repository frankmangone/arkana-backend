-- +goose Up
-- One row per subscriber a post's broadcast reached, so running a broadcast
-- again skips them and an interrupted one can be resumed.
CREATE TABLE broadcast_deliveries (
    post_id       INTEGER NOT NULL REFERENCES posts(id),
    subscriber_id INTEGER NOT NULL REFERENCES subscribers(id),
    sent_at       TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (post_id, subscriber_id)
);

-- +goose Down
DROP TABLE IF EXISTS broadcast_deliveries;
