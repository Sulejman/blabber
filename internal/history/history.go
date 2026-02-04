package history

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store provides conversation history storage
type Store struct {
	db       *sql.DB
	cfg      Config
	debugLog func(format string, args ...any)
}

// New creates a new history store
func New(cfg Config) (*Store, error) {
	if cfg.DBPath == "" {
		cfg.DBPath = DefaultDBPath()
	}
	if cfg.DBPath == "" {
		return nil, fmt.Errorf("no database path configured")
	}

	// Ensure directory exists
	if err := ensureDBDir(cfg.DBPath); err != nil {
		return nil, err
	}

	// Open database with modernc.org/sqlite driver
	db, err := sql.Open("sqlite", cfg.DBPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// Test connection
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	// Initialize schema
	if err := initSchema(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to initialize schema: %w", err)
	}

	s := &Store{
		db:       db,
		cfg:      cfg,
		debugLog: func(format string, args ...any) {}, // no-op default
	}

	return s, nil
}

// SetDebugLogger sets a debug logging function
func (s *Store) SetDebugLogger(fn func(format string, args ...any)) {
	s.debugLog = fn
}

// Close closes the database connection
func (s *Store) Close() error {
	return s.db.Close()
}

// AddMessage adds a message to the history
func (s *Store) AddMessage(ctx context.Context, msg Message) error {
	s.debugLog("Adding message: session=%s role=%s source=%s len=%d",
		msg.SessionID, msg.Role, msg.Source, len(msg.Content))

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO messages (session_id, role, content, source, file_path, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, msg.SessionID, msg.Role, msg.Content, msg.Source, msg.FilePath, time.Now())

	if err != nil {
		return fmt.Errorf("failed to insert message: %w", err)
	}

	return nil
}

// GetContext retrieves conversation context for prompts
func (s *Store) GetContext(ctx context.Context, sessionID string) (*ConversationContext, error) {
	s.debugLog("Getting context for session: %s", sessionID)

	result := &ConversationContext{}

	// Get recent summaries (ordered oldest to newest for prompt)
	summaries, err := s.getSummaries(ctx, sessionID, 5)
	if err != nil {
		s.debugLog("Error getting summaries: %v", err)
		// Non-fatal, continue without summaries
	} else {
		result.Summaries = summaries
		s.debugLog("Got %d summaries", len(summaries))
	}

	// Get recent messages (not compacted)
	messages, err := s.getRecentMessages(ctx, sessionID, s.cfg.RecentMessageLimit)
	if err != nil {
		s.debugLog("Error getting recent messages: %v", err)
		// Non-fatal, continue without messages
	} else {
		result.RecentMessages = messages
		s.debugLog("Got %d recent messages", len(messages))
	}

	return result, nil
}

// getSummaries retrieves recent summaries for a session
func (s *Store) getSummaries(ctx context.Context, sessionID string, limit int) ([]Summary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, session_id, content, key_facts, decisions, message_count, start_time, end_time, created_at
		FROM summaries
		WHERE session_id = ?
		ORDER BY created_at ASC
		LIMIT ?
	`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var summaries []Summary
	for rows.Next() {
		var sum Summary
		var keyFactsJSON, decisionsJSON sql.NullString
		var startTime, endTime sql.NullTime

		err := rows.Scan(
			&sum.ID, &sum.SessionID, &sum.Content,
			&keyFactsJSON, &decisionsJSON, &sum.MessageCount,
			&startTime, &endTime, &sum.CreatedAt,
		)
		if err != nil {
			return nil, err
		}

		if keyFactsJSON.Valid {
			json.Unmarshal([]byte(keyFactsJSON.String), &sum.KeyFacts)
		}
		if decisionsJSON.Valid {
			json.Unmarshal([]byte(decisionsJSON.String), &sum.Decisions)
		}
		if startTime.Valid {
			sum.StartTime = startTime.Time
		}
		if endTime.Valid {
			sum.EndTime = endTime.Time
		}

		summaries = append(summaries, sum)
	}

	return summaries, rows.Err()
}

// getRecentMessages retrieves recent non-compacted messages
func (s *Store) getRecentMessages(ctx context.Context, sessionID string, limit int) ([]Message, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, session_id, role, content, source, file_path, created_at, compacted, summary_id
		FROM messages
		WHERE session_id = ? AND compacted = 0
		ORDER BY created_at DESC
		LIMIT ?
	`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var messages []Message
	for rows.Next() {
		var msg Message
		var source, filePath sql.NullString
		var summaryID sql.NullInt64

		err := rows.Scan(
			&msg.ID, &msg.SessionID, &msg.Role, &msg.Content,
			&source, &filePath, &msg.CreatedAt, &msg.Compacted, &summaryID,
		)
		if err != nil {
			return nil, err
		}

		if source.Valid {
			msg.Source = source.String
		}
		if filePath.Valid {
			msg.FilePath = filePath.String
		}
		if summaryID.Valid {
			id := summaryID.Int64
			msg.SummaryID = &id
		}

		messages = append(messages, msg)
	}

	// Reverse to get oldest first (for prompt)
	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}

	return messages, rows.Err()
}

// GetMessagesForCompaction returns messages older than threshold that haven't been compacted
func (s *Store) GetMessagesForCompaction(ctx context.Context, sessionID string, threshold time.Duration, limit int) ([]Message, error) {
	cutoff := time.Now().Add(-threshold)

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, session_id, role, content, source, file_path, created_at, compacted, summary_id
		FROM messages
		WHERE session_id = ? AND compacted = 0 AND created_at < ?
		ORDER BY created_at ASC
		LIMIT ?
	`, sessionID, cutoff, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var messages []Message
	for rows.Next() {
		var msg Message
		var source, filePath sql.NullString
		var summaryID sql.NullInt64

		err := rows.Scan(
			&msg.ID, &msg.SessionID, &msg.Role, &msg.Content,
			&source, &filePath, &msg.CreatedAt, &msg.Compacted, &summaryID,
		)
		if err != nil {
			return nil, err
		}

		if source.Valid {
			msg.Source = source.String
		}
		if filePath.Valid {
			msg.FilePath = filePath.String
		}
		if summaryID.Valid {
			id := summaryID.Int64
			msg.SummaryID = &id
		}

		messages = append(messages, msg)
	}

	return messages, rows.Err()
}

// SaveSummary saves a summary and marks messages as compacted
func (s *Store) SaveSummary(ctx context.Context, summary *Summary, messageIDs []int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Encode JSON arrays
	keyFactsJSON, _ := json.Marshal(summary.KeyFacts)
	decisionsJSON, _ := json.Marshal(summary.Decisions)

	// Insert summary
	result, err := tx.ExecContext(ctx, `
		INSERT INTO summaries (session_id, content, key_facts, decisions, message_count, start_time, end_time)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, summary.SessionID, summary.Content, string(keyFactsJSON), string(decisionsJSON),
		summary.MessageCount, summary.StartTime, summary.EndTime)
	if err != nil {
		return fmt.Errorf("failed to insert summary: %w", err)
	}

	summaryID, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("failed to get summary ID: %w", err)
	}

	// Mark messages as compacted
	if len(messageIDs) > 0 {
		placeholders := make([]string, len(messageIDs))
		args := make([]interface{}, len(messageIDs)+1)
		args[0] = summaryID
		for i, id := range messageIDs {
			placeholders[i] = "?"
			args[i+1] = id
		}

		query := fmt.Sprintf(`
			UPDATE messages SET compacted = 1, summary_id = ?
			WHERE id IN (%s)
		`, strings.Join(placeholders, ","))

		_, err = tx.ExecContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("failed to mark messages as compacted: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	s.debugLog("Saved summary with %d messages", len(messageIDs))
	return nil
}

// GetDistinctSessionIDs returns all session IDs with uncompacted messages
func (s *Store) GetDistinctSessionIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT session_id FROM messages WHERE compacted = 0
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}

// PruneOldSummaries removes summaries older than the given duration
func (s *Store) PruneOldSummaries(ctx context.Context, age time.Duration) (int64, error) {
	cutoff := time.Now().Add(-age)

	result, err := s.db.ExecContext(ctx, `
		DELETE FROM summaries WHERE created_at < ?
	`, cutoff)
	if err != nil {
		return 0, err
	}

	return result.RowsAffected()
}

// Search performs full-text search on message history.
// Uses FTS5 if available, falls back to LIKE queries.
func (s *Store) Search(ctx context.Context, sessionID, query string) ([]Message, error) {
	s.debugLog("Searching for %q in session %s", query, sessionID)

	// Try FTS5 first
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id, m.session_id, m.role, m.content, m.source, m.file_path, m.created_at, m.compacted, m.summary_id
		FROM messages m
		JOIN messages_fts fts ON m.id = fts.rowid
		WHERE messages_fts MATCH ? AND m.session_id = ?
		ORDER BY m.created_at DESC
		LIMIT 20
	`, query, sessionID)

	if err != nil {
		s.debugLog("FTS5 search failed, falling back to LIKE: %v", err)
		// Fall back to LIKE query
		return s.searchWithLike(ctx, sessionID, query)
	}
	defer rows.Close()

	return s.scanMessages(rows)
}

// searchWithLike performs a LIKE-based search (fallback when FTS5 unavailable)
func (s *Store) searchWithLike(ctx context.Context, sessionID, query string) ([]Message, error) {
	likeQuery := "%" + query + "%"
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, session_id, role, content, source, file_path, created_at, compacted, summary_id
		FROM messages
		WHERE session_id = ? AND content LIKE ?
		ORDER BY created_at DESC
		LIMIT 20
	`, sessionID, likeQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return s.scanMessages(rows)
}

// scanMessages scans rows into a slice of Messages
func (s *Store) scanMessages(rows *sql.Rows) ([]Message, error) {
	var messages []Message
	for rows.Next() {
		var msg Message
		var source, filePath sql.NullString
		var summaryID sql.NullInt64

		err := rows.Scan(
			&msg.ID, &msg.SessionID, &msg.Role, &msg.Content,
			&source, &filePath, &msg.CreatedAt, &msg.Compacted, &summaryID,
		)
		if err != nil {
			return nil, err
		}

		if source.Valid {
			msg.Source = source.String
		}
		if filePath.Valid {
			msg.FilePath = filePath.String
		}
		if summaryID.Valid {
			id := summaryID.Int64
			msg.SummaryID = &id
		}

		messages = append(messages, msg)
	}

	return messages, rows.Err()
}

// GenerateSessionID creates a session ID from project path and optional session name
func GenerateSessionID(projectPath, sessionName string) string {
	// Hash the project path for consistent session grouping
	hash := hashPath(projectPath)
	if sessionName == "" {
		sessionName = "default"
	}
	return fmt.Sprintf("%s:%s", hash, sessionName)
}

// hashPath creates a filesystem-safe key from a path (same as session package)
func hashPath(path string) string {
	clean := strings.ReplaceAll(path, "/", "_")
	clean = strings.ReplaceAll(clean, ":", "_")
	if len(clean) > 50 {
		clean = clean[len(clean)-50:]
	}
	return clean
}
