package store

import (
	"database/sql"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"time"
)

type migration struct {
	name string // the file's name without .sql
	sql  string
}

// loadMigrations reads the .sql files of fsys's migrations folder, in the order of their names.
func loadMigrations(fsys fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, "migrations")
	if err != nil {
		return nil, err
	}
	var out []migration
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".sql")
		if e.IsDir() || !ok {
			continue
		}
		text, err := fs.ReadFile(fsys, path.Join("migrations", e.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, migration{name: name, sql: string(text)})
	}
	return out, nil
}

func mustLoadMigrations(fsys fs.FS) []migration {
	out, err := loadMigrations(fsys)
	if err != nil {
		panic(err)
	}
	return out
}

func migrate(db *sql.DB) error { return applyMigrations(db, migrations) }

// migrateTo applies the first to steps, as a database that a binary of that time made.
func migrateTo(db *sql.DB, to int) error { return applyMigrations(db, migrations[:to]) }

// applyMigrations applies the steps a database has not run yet, each with its row in schema_migrations in the same
// transaction. A database from before that table counted its steps in PRAGMA user_version: its first steps are taken
// as applied up to that number.
func applyMigrations(db *sql.DB, steps []migration) error {
	applied, err := appliedMigrations(db)
	if err != nil {
		return err
	}
	for _, m := range steps {
		if applied[m.name] {
			continue
		}
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(m.sql); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", m.name, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (name, applied_at) VALUES (?, ?)`, m.name, stamp(time.Now())); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", m.name, err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func appliedMigrations(db *sql.DB) (map[string]bool, error) {
	var found int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'schema_migrations'`).Scan(&found); err != nil {
		return nil, err
	}
	if found == 0 {
		if err := startSchemaMigrations(db); err != nil {
			return nil, err
		}
	}
	rows, err := db.Query(`SELECT name FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	applied := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		applied[name] = true
	}
	return applied, rows.Err()
}

// startSchemaMigrations makes schema_migrations with a row for each step that PRAGMA user_version says ran.
func startSchemaMigrations(db *sql.DB) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("the database ran %d steps and this binary knows only %d: it is from a newer kamar", version, len(migrations))
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
	name       TEXT PRIMARY KEY,
	applied_at TEXT NOT NULL
)`); err != nil {
		return err
	}
	now := stamp(time.Now())
	for _, m := range migrations[:version] {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO schema_migrations (name, applied_at) VALUES (?, ?)`, m.name, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}
