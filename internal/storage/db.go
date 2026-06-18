package storage

import (
	"database/sql"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // pure-Go SQLite, no CGO required
)

// DB wraps a SQLite connection.
type DB struct {
	db *sql.DB
}

// Open opens (or creates) the SQLite database at path and runs schema migrations.
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}

	// WAL mode for concurrent readers; busy_timeout avoids SQLITE_BUSY on concurrent writes.
	db, err := sql.Open("sqlite", path+"?_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		return nil, err
	}

	// Verify connection
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}

	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}

	return &DB{db: db}, nil
}

// Close closes the database connection.
func (d *DB) Close() error {
	return d.db.Close()
}

func migrate(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS usage_events (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			ts            DATETIME NOT NULL,
			model         TEXT     NOT NULL DEFAULT 'unknown',
			prompt        INTEGER  NOT NULL DEFAULT 0,
			completion    INTEGER  NOT NULL DEFAULT 0,
			total         INTEGER  NOT NULL DEFAULT 0,
			daily_quota   INTEGER  NOT NULL DEFAULT 0,
			daily_used    INTEGER  NOT NULL DEFAULT 0,
			daily_remain  INTEGER  NOT NULL DEFAULT 0,
			latency_ms    INTEGER  NOT NULL DEFAULT 0
		);
		CREATE INDEX IF NOT EXISTS idx_ts    ON usage_events(ts);
		CREATE INDEX IF NOT EXISTS idx_model ON usage_events(model);
	`)
	return err
}
