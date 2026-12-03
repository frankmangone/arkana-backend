-- +goose Up
-- One row per (post, user, kind). `kind` is validated in Go (models.Flag) rather
-- than with a CHECK constraint, so adding a new kind never needs a table rebuild.
CREATE TABLE user_post_flags (
    post_id    INTEGER NOT NULL,
    user_id    INTEGER NOT NULL,
    kind       TEXT NOT NULL,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (post_id, user_id, kind),
    FOREIGN KEY (post_id) REFERENCES posts(id),
    FOREIGN KEY (user_id) REFERENCES users(id)
);
CREATE INDEX idx_user_post_flags_user_kind ON user_post_flags(user_id, kind, created_at);

INSERT INTO user_post_flags (post_id, user_id, kind, created_at)
SELECT post_id, user_id, 'read', created_at FROM post_reads;

DROP TABLE post_reads;

-- +goose Down
CREATE TABLE post_reads (
    post_id    INTEGER NOT NULL,
    user_id    INTEGER NOT NULL,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (post_id, user_id),
    FOREIGN KEY (post_id) REFERENCES posts(id),
    FOREIGN KEY (user_id) REFERENCES users(id)
);

INSERT INTO post_reads (post_id, user_id, created_at)
SELECT post_id, user_id, created_at FROM user_post_flags WHERE kind = 'read';

DROP TABLE user_post_flags;
