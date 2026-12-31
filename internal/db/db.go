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

// Migrationen mit expliziten Versionen (nicht Index-basiert), damit alte
// DBs (Versionen 1..14 aus der alten Liste) die neue v100-Migration
// ausführen können. Sauberes Endschema: frische DBs entstehen aus den
// CREATE-Statements v1..v10; v100 entfernt das historische agent_report
// physisch aus alten DBs (und ist ein No-op auf neuen).
type migration struct {
	version int
	stmt    string
}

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
		description TEXT NOT NULL CHECK (length(description) >= 1 AND length(description) <= 255),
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

// migrations: Schema v1..v10 + v100 (agent_report aus alten DBs physisch
// entfernen; auf neuen DBs ein tolerierter No-op).
var migrations = func() []migration {
	out := make([]migration, 0, len(schema)+1)
	for i, s := range schema {
		out = append(out, migration{version: i + 1, stmt: s})
	}
	return append(out, migration{version: 100, stmt: `ALTER TABLE tasks DROP COLUMN agent_report;`})
}()

func (d *DB) migrate(ctx context.Context) error {
	if _, err := d.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY)`); err != nil {
		return fmt.Errorf("db: migration bootstrap: %w", err)
	}
	for _, m := range migrations {
		var count int
		if err := d.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, m.version).Scan(&count); err != nil {
			return fmt.Errorf("db: migration check: %w", err)
		}
		if count > 0 {
			continue
		}
		if err := d.Tx(ctx, func(tx TxIface) error {
			_, err := tx.ExecContext(ctx, m.stmt)
			// Toleranz für Schema-Historie: DROP auf nicht existenter Spalte
			// (neue DB) und ADD auf existenter Spalte (alte DB) sind No-ops.
			if err != nil && migrationIsNoop(m.stmt, err) {
				err = nil
			}
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES (?)`, m.version)
			return err
		}); err != nil {
			return fmt.Errorf("db: migration %d: %w", m.version, err)
		}
	}
	return nil
}

// migrationIsNoop erkennt die beiden Schema-Historie-Fälle, die kein Fehler
// sind: DROP COLUMN auf fehlender Spalte, ADD COLUMN auf vorhandener Spalte.
func migrationIsNoop(stmt string, err error) bool {
	es := err.Error()
	if strings.Contains(stmt, "DROP COLUMN") && strings.Contains(es, "no such column") {
		return true
	}
	if strings.Contains(stmt, "ADD COLUMN") && strings.Contains(es, "duplicate column") {
		return true
	}
	return false
}
