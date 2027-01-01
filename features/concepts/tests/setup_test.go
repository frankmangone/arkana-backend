package tests

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

const testAdminSecret = "test-admin-secret"

// setupTestDB builds the concept tables from the real migration, so the tests
// and production cannot drift apart.
func setupTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	// Every connection to ":memory:" is its own database.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })

	migration, err := os.ReadFile("../../../migrations/20270101000001_add_concepts.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(migration), "-- +goose Down")

	_, err = db.Exec(`
		CREATE TABLE posts (
			id              INTEGER PRIMARY KEY AUTOINCREMENT,
			path_identifier TEXT UNIQUE NOT NULL
		);
		CREATE TABLE post_contents (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			post_id    INTEGER NOT NULL REFERENCES posts(id),
			deleted_at TIMESTAMP
		);
		INSERT INTO posts (path_identifier) VALUES
			('zk/sum-check'), ('zk/sigma'), ('zk/deleted');
		INSERT INTO post_contents (post_id, deleted_at) VALUES
			(1, NULL), (2, NULL), (3, CURRENT_TIMESTAMP);
	` + up)
	if err != nil {
		t.Fatal(err)
	}

	return db
}
