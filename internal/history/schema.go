package history

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
)

// Schema version for migrations
const schemaVersion = 2

// initSchema creates the database schema if it doesn't exist
func initSchema(db *sql.DB) error {
	// Create schema version table
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS schema_version (
			version INTEGER PRIMARY KEY
		)
	`)
	if err != nil {
		return fmt.Errorf("failed to create schema_version table: %w", err)
	}

	// Check current version
	var version int
	err = db.QueryRow("SELECT version FROM schema_version LIMIT 1").Scan(&version)
	if err == sql.ErrNoRows {
		version = 0
	} else if err != nil {
		return fmt.Errorf("failed to get schema version: %w", err)
	}

	// Apply migrations
	if version < 1 {
		if err := migrateToV1(db); err != nil {
			return err
		}
	}

	if version < 2 {
		if err := migrateToV2(db); err != nil {
			return err
		}
	}

	return nil
}

// migrateToV1 creates the initial schema
func migrateToV1(db *sql.DB) error {
	// Create messages table
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS messages (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			session_id TEXT NOT NULL,
			role TEXT NOT NULL CHECK(role IN ('user', 'assistant')),
			content TEXT NOT NULL,
			source TEXT,
			file_path TEXT,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			compacted INTEGER DEFAULT 0,
			summary_id INTEGER REFERENCES summaries(id)
		)
	`)
	if err != nil {
		return fmt.Errorf("failed to create messages table: %w", err)
	}

	// Create summaries table
	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS summaries (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			session_id TEXT NOT NULL,
			content TEXT NOT NULL,
			key_facts TEXT,
			decisions TEXT,
			message_count INTEGER,
			start_time TIMESTAMP,
			end_time TIMESTAMP,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)
	`)
	if err != nil {
		return fmt.Errorf("failed to create summaries table: %w", err)
	}

	// Create indexes
	_, err = db.Exec(`CREATE INDEX IF NOT EXISTS idx_messages_session ON messages(session_id, created_at)`)
	if err != nil {
		return fmt.Errorf("failed to create messages index: %w", err)
	}

	_, err = db.Exec(`CREATE INDEX IF NOT EXISTS idx_summaries_session ON summaries(session_id, created_at)`)
	if err != nil {
		return fmt.Errorf("failed to create summaries index: %w", err)
	}

	// Update schema version
	_, err = db.Exec(`INSERT OR REPLACE INTO schema_version (version) VALUES (1)`)
	if err != nil {
		return fmt.Errorf("failed to update schema version: %w", err)
	}

	return nil
}

// migrateToV2 adds FTS5 full-text search support
func migrateToV2(db *sql.DB) error {
	// Try to create FTS5 virtual table - may fail if FTS5 is not compiled in
	_, err := db.Exec(`
		CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(
			content,
			content=messages,
			content_rowid=id
		)
	`)
	if err != nil {
		// FTS5 not available - this is non-fatal, we'll fall back to LIKE queries
		// Just update schema version and continue
		_, verr := db.Exec(`INSERT OR REPLACE INTO schema_version (version) VALUES (2)`)
		if verr != nil {
			return fmt.Errorf("failed to update schema version: %w", verr)
		}
		return nil
	}

	// Create triggers to keep FTS index in sync
	_, err = db.Exec(`
		CREATE TRIGGER IF NOT EXISTS messages_ai AFTER INSERT ON messages BEGIN
			INSERT INTO messages_fts(rowid, content) VALUES (new.id, new.content);
		END
	`)
	if err != nil {
		// Non-fatal
	}

	_, err = db.Exec(`
		CREATE TRIGGER IF NOT EXISTS messages_ad AFTER DELETE ON messages BEGIN
			INSERT INTO messages_fts(messages_fts, rowid, content) VALUES('delete', old.id, old.content);
		END
	`)
	if err != nil {
		// Non-fatal
	}

	_, err = db.Exec(`
		CREATE TRIGGER IF NOT EXISTS messages_au AFTER UPDATE ON messages BEGIN
			INSERT INTO messages_fts(messages_fts, rowid, content) VALUES('delete', old.id, old.content);
			INSERT INTO messages_fts(rowid, content) VALUES (new.id, new.content);
		END
	`)
	if err != nil {
		// Non-fatal
	}

	// Populate FTS with existing data
	_, _ = db.Exec(`INSERT INTO messages_fts(rowid, content) SELECT id, content FROM messages`)

	// Update schema version
	_, err = db.Exec(`INSERT OR REPLACE INTO schema_version (version) VALUES (2)`)
	if err != nil {
		return fmt.Errorf("failed to update schema version: %w", err)
	}

	return nil
}

// ensureDBDir ensures the database directory exists
func ensureDBDir(dbPath string) error {
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create database directory: %w", err)
	}
	return nil
}

// DefaultDBPath returns the default path for the history database
func DefaultDBPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "blabber", "history.db")
}
