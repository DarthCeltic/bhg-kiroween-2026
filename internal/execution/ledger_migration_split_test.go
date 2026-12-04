package execution

import (
	"context"
	"database/sql"
	"strings"
	"testing"
)

func TestSplitMigrationStatementsKeepsTriggerAndQuotedSemicolonsTogether(t *testing.T) {
	schema := []byte(`-- header comment; ignored
CREATE TABLE split_probe (value TEXT NOT NULL);
CREATE TRIGGER split_probe_no_update BEFORE UPDATE ON split_probe
BEGIN
    SELECT CASE WHEN OLD.value = 'END; BEGIN' THEN RAISE(ABORT, 'trigger; blocked') END;
END;
INSERT INTO split_probe(value) VALUES ('END; BEGIN');
-- trailing comment; ignored
`)
	statements, err := splitMigrationStatements(schema)
	if err != nil {
		t.Fatalf("splitMigrationStatements(adversarial synthetic schema) error = %v", err)
	}
	if len(statements) != 3 {
		t.Fatalf("splitMigrationStatements() returned %d statements, want 3: %#v", len(statements), statements)
	}
	if !strings.Contains(statements[1], "SELECT CASE WHEN") || !strings.Contains(statements[1], "END;\nEND;") {
		t.Fatalf("trigger body was split at an internal semicolon: %q", statements[1])
	}

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory statement parser test database: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin migration statement parser test transaction: %v", err)
	}
	for index, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			_ = tx.Rollback()
			t.Fatalf("execute split statement %d: %v\n%s", index+1, err, statement)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit split migration statement test: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE split_probe SET value='replacement'`); err == nil {
		t.Fatal("trigger allowed an update whose original value matches the CASE guard")
	}
	var stored string
	if err := db.QueryRowContext(ctx, `SELECT value FROM split_probe`).Scan(&stored); err != nil {
		t.Fatalf("read row after trigger rejection: %v", err)
	}
	if stored != "END; BEGIN" {
		t.Fatalf("stored value after trigger rejection = %q, want original", stored)
	}
}
