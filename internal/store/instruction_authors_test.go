// Tests for migration 0026: a revision's author is saved in the same transaction as its text,
// and the authors 0.4.0 kept in kv rows move onto the revisions.

package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

// A save that fails after the revision row is written leaves nothing behind: no layer, no
// revision, no author.
func TestSaveInstructionLayerByIsOneTransaction(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	at := time.Unix(1_800_000_000, 0)
	author := `{"by":"lead:alpha","human_said":"add it"}`
	if _, err := db.SaveInstructionLayerBy(ctx, "project", "1", "- One.\n", false, at, 20, author); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, `CREATE TRIGGER fail_layer AFTER UPDATE ON instruction_layers
		BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveInstructionLayerBy(ctx, "project", "1", "- One.\n- Two.\n", false, at, 20, author); err == nil {
		t.Fatal("the failed save reported success")
	}
	layer, err := db.GetInstructionLayer(ctx, "project", "1")
	if err != nil || layer.Revision != 1 || layer.BodyMD != "- One.\n" {
		t.Fatalf("layer %+v %v", layer, err)
	}
	revisions, err := db.ListInstructionRevisions(ctx, "project", "1")
	if err != nil || len(revisions) != 1 || revisions[0].AuthorJSON != author {
		t.Fatalf("revisions %+v %v", revisions, err)
	}
	// The human's save records no author.
	if _, err := db.db.ExecContext(ctx, `DROP TRIGGER fail_layer`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveInstructionLayer(ctx, "project", "1", "Mine.", false, at, 20); err != nil {
		t.Fatal(err)
	}
	human, err := db.GetInstructionRevision(ctx, "project", "1", 2)
	if err != nil || human.AuthorJSON != "" {
		t.Fatalf("human revision %+v %v", human, err)
	}
}

// Migration 0026 copies the kv author records onto their revisions and removes the kv rows.
func TestMigration0026MovesAuthors(t *testing.T) {
	ctx := context.Background()
	raw, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	db := &Store{db: raw}
	t.Cleanup(func() { _ = db.Close() })
	migrations, err := loadMigrations(migrationFiles)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at INTEGER NOT NULL DEFAULT (unixepoch()))`); err != nil {
		t.Fatal(err)
	}
	for _, item := range migrations[:25] {
		if err := db.apply(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	for _, stmt := range []string{
		`INSERT INTO instruction_revisions (scope, key, revision, body_md, created_at) VALUES
			('standing', 'orchestrator', 1, 'a', 1), ('standing', 'orchestrator', 2, 'b', 2),
			('project', '3', 1, 'c', 3), ('project', '4', 1, 'd', 4)`,
		`INSERT INTO kv (key, value) VALUES
			('instructions.authors.standing/orchestrator', '{"2":{"by":"orchestrator","human_said":"say b","at":"2026-12-03T00:00:00Z"}}'),
			('instructions.authors.project/4', 'not json'),
			('other', 'kept')`,
	} {
		if _, err := raw.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"standing/orchestrator/1": "",
		"standing/orchestrator/2": `{"by":"orchestrator","human_said":"say b","at":"2026-12-03T00:00:00Z"}`,
		"project/3/1":             "",
		"project/4/1":             "",
	}
	for _, c := range []struct {
		scope, key string
		revision   int
		name       string
	}{{"standing", "orchestrator", 1, "standing/orchestrator/1"}, {"standing", "orchestrator", 2, "standing/orchestrator/2"},
		{"project", "3", 1, "project/3/1"}, {"project", "4", 1, "project/4/1"}} {
		r, err := db.GetInstructionRevision(ctx, c.scope, c.key, c.revision)
		if err != nil || r.AuthorJSON != want[c.name] {
			t.Errorf("%s: %q %v, want %q", c.name, r.AuthorJSON, err, want[c.name])
		}
	}
	if _, err := db.GetKV(ctx, "instructions.authors.standing/orchestrator"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the kv author row is still there: %v", err)
	}
	if value, err := db.GetKV(ctx, "other"); err != nil || value != "kept" {
		t.Fatalf("an unrelated kv row: %q %v", value, err)
	}
}
