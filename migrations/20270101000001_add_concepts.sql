-- +goose Up
CREATE TABLE concepts (
    slug    TEXT PRIMARY KEY,
    area    TEXT NOT NULL,
    kind_of TEXT
);

CREATE TABLE concept_translations (
    concept_slug TEXT NOT NULL REFERENCES concepts(slug),
    lang         TEXT NOT NULL,
    title        TEXT NOT NULL,
    summary      TEXT NOT NULL,
    aliases      TEXT NOT NULL,
    body         TEXT NOT NULL,
    PRIMARY KEY (concept_slug, lang)
);

CREATE TABLE concept_requires (
    concept_slug  TEXT NOT NULL REFERENCES concepts(slug),
    requires_slug TEXT NOT NULL REFERENCES concepts(slug),
    position      INTEGER NOT NULL,
    PRIMARY KEY (concept_slug, requires_slug)
);

CREATE TABLE concept_posts (
    concept_slug TEXT NOT NULL REFERENCES concepts(slug),
    post_id      INTEGER NOT NULL REFERENCES posts(id),
    position     INTEGER NOT NULL,
    PRIMARY KEY (concept_slug, post_id)
);

-- +goose Down
DROP TABLE IF EXISTS concept_posts;
DROP TABLE IF EXISTS concept_requires;
DROP TABLE IF EXISTS concept_translations;
DROP TABLE IF EXISTS concepts;
