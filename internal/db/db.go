// Package db provides the SQLite connection, migrations and low-level
// transaction helpers for the Kanban app.
package db

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// DB wraps a *sql.DB with app-specific helpers.
type DB struct {
	db *sql.DB
}

// Open opens (and if necessary creates) the SQLite database at path and
// applies all migrations. Pragmas WAL, foreign_keys and busy_timeout are
// set for every connection via DSN parameters.
func Open(ctx context.Context, path string) (*DB, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("db: create dir: %w", err)
		}
	}
	dsn := path
	if !strings.Contains(path, "?") {
		dsn = path + "?"
	} else {
		dsn += "&"
	}
	dsn += "_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(10000)"
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("db: open: %w", err)
	}
	sqlDB.SetMaxOpenConns(1) // single writer; readers share the same conn pool cheaply
	if err := sqlDB.PingContext(ctx); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("db: ping: %w", err)
	}
	d := &DB{db: sqlDB}
	if err := d.migrate(ctx); err != nil {
		sqlDB.Close()
		return nil, err
	}
	return d, nil
}

// Close closes the underlying database.
func (d *DB) Close() error { return d.db.Close() }

// SQLDB exposes the raw handle for tests.
func (d *DB) SQLDB() *sql.DB { return d.db }

// TxIface is the subset of *sql.Tx / *sql.Conn used inside transactions.
type TxIface interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// TxRead runs fn in a plain read transaction (BEGIN, keine Schreibsperre).
func (d *DB) TxRead(ctx context.Context, fn func(tx TxIface) error) error {
	conn, err := d.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("db: conn: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN"); err != nil {
		return fmt.Errorf("db: begin: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		}
	}()
	if err := fn(conn); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("db: commit: %w", err)
	}
	committed = true
	return nil
}

// Tx runs fn inside a BEGIN IMMEDIATE transaction. On success it commits,
// on error it rolls back.
func (d *DB) Tx(ctx context.Context, fn func(tx TxIface) error) error {
	conn, err := d.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("db: conn: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("db: begin: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		}
	}()
	if err := fn(conn); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("db: commit: %w", err)
	}
	committed = true
	return nil
}

// Das Schema: reine CREATE-Statements, bei jedem Start idempotent
// durchlaufen (IF NOT EXISTS). Keine Versionshistorie, keine ALTERs.
var schema = []string{
	`CREATE TABLE IF NOT EXISTS projects (
		id INTEGER PRIMARY KEY,
		key TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		next_task_number INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		archived INTEGER NOT NULL DEFAULT 0,
		last_activity TEXT NOT NULL DEFAULT ''
	);`,
	`CREATE TABLE IF NOT EXISTS lanes (
		id INTEGER PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		position INTEGER NOT NULL,
		is_done INTEGER NOT NULL DEFAULT 0
	);`,
	`CREATE TABLE IF NOT EXISTS labels (
		id INTEGER PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		color TEXT NOT NULL DEFAULT '#888888'
	);`,
	`CREATE TABLE IF NOT EXISTS modules (
		id INTEGER PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		name TEXT NOT NULL
	);`,
	`CREATE TABLE IF NOT EXISTS priorities (
		id INTEGER PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		color TEXT NOT NULL DEFAULT '#888888',
		rank INTEGER NOT NULL DEFAULT 0
	);`,
	`CREATE TABLE IF NOT EXISTS tasks (
		id INTEGER PRIMARY KEY,
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		number INTEGER NOT NULL,
		lane_id INTEGER NOT NULL REFERENCES lanes(id),
		position INTEGER NOT NULL,
		description TEXT NOT NULL CHECK (length(description) >= 1 AND length(description) <= 10000),
		owner TEXT NOT NULL DEFAULT '',
		result TEXT NOT NULL DEFAULT '',
		label_id INTEGER REFERENCES labels(id) ON DELETE SET NULL,
		module_id INTEGER REFERENCES modules(id) ON DELETE SET NULL,
		priority_id INTEGER REFERENCES priorities(id) ON DELETE SET NULL,
		due_date TEXT,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		UNIQUE (project_id, number)
	);`,
	`CREATE INDEX IF NOT EXISTS idx_tasks_lane ON tasks(lane_id, position);`,
	`CREATE INDEX IF NOT EXISTS idx_tasks_project ON tasks(project_id);`,
	`CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);`,
	`CREATE TABLE IF NOT EXISTS project_owners (
		project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
		owner TEXT NOT NULL,
		PRIMARY KEY (project_id, owner)
	);`,
}

// migrate stellt das Schema her: alle CREATE-Statements idempotent
// ausführen. Bestehende Tabellen/Spalten bleiben unangetastet.
func (d *DB) migrate(ctx context.Context) error {
	for _, stmt := range schema {
		if _, err := d.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("db: schema: %w", err)
		}
	}
	// Historische Spalte aus alten DBs killing: tolerant, No-op auf neuen.
	_, _ = d.db.ExecContext(ctx, `ALTER TABLE tasks DROP COLUMN agent_report`)
	// Lane umbenannt: "In Bearbeitung" -> "In Arbeit"
	_, _ = d.db.ExecContext(ctx, `UPDATE lanes SET name = 'In Arbeit' WHERE name = 'In Bearbeitung'`)
	// Fälligkeiten einmalig von RFC3339 (UTC) auf reines lokales Datum
	// umrechnen. Idempotent: nach der Umrechnung enthält kein Wert mehr "T".
	_, _ = d.db.ExecContext(ctx, `UPDATE tasks SET due_date = strftime('%Y-%m-%d', due_date, 'localtime') WHERE due_date LIKE '____-__-__T%'`)
	// description-Limit 255 -> 1024 (AGENTS-27): SQLite kann CHECKs nicht
	// ändern, bestehende DBs brauchen einen Rebuild der tasks-Tabelle.
	// Idempotent: nur wenn die alte Constraint noch existsiert.
	var tableSQL string
	if err := d.db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type='table' AND name='tasks'`).Scan(&tableSQL); err == nil && (strings.Contains(tableSQL, "<= 255") || strings.Contains(tableSQL, "<= 1024")) {
		rebuild := []string{
			`CREATE TABLE tasks_new (
				id INTEGER PRIMARY KEY,
				project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
				number INTEGER NOT NULL,
				lane_id INTEGER NOT NULL REFERENCES lanes(id),
				position INTEGER NOT NULL,
				description TEXT NOT NULL CHECK (length(description) >= 1 AND length(description) <= 10000),
				owner TEXT NOT NULL DEFAULT '',
				result TEXT NOT NULL DEFAULT '',
				label_id INTEGER REFERENCES labels(id) ON DELETE SET NULL,
				module_id INTEGER REFERENCES modules(id) ON DELETE SET NULL,
				priority_id INTEGER REFERENCES priorities(id) ON DELETE SET NULL,
				due_date TEXT,
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL,
				UNIQUE (project_id, number)
			);`,
			`INSERT INTO tasks_new SELECT id, project_id, number, lane_id, position, description, owner, result, label_id, module_id, priority_id, due_date, created_at, updated_at FROM tasks;`,
			`DROP TABLE tasks;`,
			`ALTER TABLE tasks_new RENAME TO tasks;`,
			`CREATE INDEX IF NOT EXISTS idx_tasks_lane ON tasks(lane_id, position);`,
			`CREATE INDEX IF NOT EXISTS idx_tasks_project ON tasks(project_id);`,
		}
		for _, stmt := range rebuild {
			if _, err := d.db.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("db: migrate tasks rebuild: %w", err)
			}
		}
	}
	return nil
}
