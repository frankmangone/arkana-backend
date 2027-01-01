package tests

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	"arkana/features/concepts/models"
	"arkana/features/concepts/services"
)

// The shared test database has one connection, which cannot show a publish
// landing in the middle of a read. This one is a file with several.
func setupConcurrentDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", t.TempDir()+"/t.db?_journal_mode=WAL&_busy_timeout=5000&_txlock=deferred")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	migration, err := os.ReadFile("../../../migrations/20270101000001_add_concepts.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(migration), "-- +goose Down")
	if _, err := db.Exec(`
		CREATE TABLE posts (id INTEGER PRIMARY KEY, path_identifier TEXT UNIQUE NOT NULL);
		CREATE TABLE post_contents (id INTEGER PRIMARY KEY, post_id INTEGER, deleted_at TIMESTAMP);
		INSERT INTO posts (path_identifier) VALUES ('zk/sigma');
	` + up); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestListDuringPublishReturnsOneSet(t *testing.T) {
	svc := services.NewConceptService(setupConcurrentDB(t))
	mustReplace(t, svc, valid("a"), valid("b", "requires: [a]"))

	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				done <- nil
				return
			default:
			}
			set := []models.ConceptPayload{valid("a"), valid("b", "requires: [a]")}
			if i%2 == 1 {
				set = []models.ConceptPayload{valid("c")}
			}
			if _, err := svc.Replace(set); err != nil {
				done <- err
				return
			}
		}
	}()
	defer func() {
		close(stop)
		if err := <-done; err != nil {
			t.Errorf("publish: %v", err)
		}
	}()

	for range 2000 {
		got, err := svc.List()
		if err != nil {
			t.Fatal(err)
		}
		// Each concept's title is its slug, so a mixed-up read shows here.
		for _, c := range got {
			if c.Translations["en"].Title != c.Slug || len(c.TaughtBy) != 1 {
				t.Fatalf("mixed-up concept: %+v", c)
			}
		}
	}
}
