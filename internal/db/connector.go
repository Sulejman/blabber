// Package db provides read-only database connectivity for blabber.
// Supports SQLite (via modernc.org/sqlite), PostgreSQL, and MongoDB.
package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	_ "github.com/lib/pq"  // PostgreSQL driver
	_ "modernc.org/sqlite" // SQLite driver
)

// DBConfig holds configuration for a single database connection
type DBConfig struct {
	Name     string `json:"name"`
	Driver   string `json:"driver"` // "sqlite", "postgres", "mongodb"
	DSN      string `json:"dsn"`
	ReadOnly bool   `json:"readonly"`
}

// Connector manages database connections and read-only query execution
type Connector struct {
	connections map[string]*sql.DB
	configs     map[string]DBConfig
	debugLog    func(format string, args ...any)
}

// NewConnector creates a new database connector from the given configs
func NewConnector(configs []DBConfig) (*Connector, error) {
	c := &Connector{
		connections: make(map[string]*sql.DB),
		configs:     make(map[string]DBConfig),
		debugLog:    func(format string, args ...any) {},
	}

	for _, cfg := range configs {
		if err := c.addConnection(cfg); err != nil {
			c.Close()
			return nil, fmt.Errorf("failed to connect to %s: %w", cfg.Name, err)
		}
	}

	return c, nil
}

// SetDebugLogger sets the debug logging function
func (c *Connector) SetDebugLogger(fn func(format string, args ...any)) {
	c.debugLog = fn
}

func (c *Connector) addConnection(cfg DBConfig) error {
	var driverName string
	switch cfg.Driver {
	case "sqlite":
		driverName = "sqlite"
	case "postgres", "postgresql":
		driverName = "postgres"
	case "mongodb":
		// MongoDB handled separately (not *sql.DB)
		c.configs[cfg.Name] = cfg
		return nil
	default:
		return fmt.Errorf("unsupported driver: %s", cfg.Driver)
	}

	db, err := sql.Open(driverName, cfg.DSN)
	if err != nil {
		return err
	}

	if err := db.Ping(); err != nil {
		db.Close()
		return fmt.Errorf("failed to ping %s: %w", cfg.Name, err)
	}

	c.connections[cfg.Name] = db
	c.configs[cfg.Name] = cfg
	c.debugLog("Connected to database: %s (%s)", cfg.Name, cfg.Driver)

	return nil
}

// dangerousStatements are SQL keywords that should be blocked for read-only access
var dangerousStatements = []string{
	"INSERT", "UPDATE", "DELETE", "DROP", "ALTER", "CREATE",
	"TRUNCATE", "REPLACE", "GRANT", "REVOKE",
}

// isReadOnly checks if a query is read-only
func isReadOnly(query string) bool {
	upper := strings.ToUpper(strings.TrimSpace(query))
	for _, stmt := range dangerousStatements {
		if strings.HasPrefix(upper, stmt) {
			return false
		}
	}
	return true
}

// Query executes a read-only SQL query and returns results as JSON
func (c *Connector) Query(ctx context.Context, dbName, query string) (string, error) {
	db, ok := c.connections[dbName]
	if !ok {
		return "", fmt.Errorf("database %q not found", dbName)
	}

	// Enforce read-only
	if !isReadOnly(query) {
		return "", fmt.Errorf("write operations are not allowed (read-only mode)")
	}

	c.debugLog("Executing query on %s: %s", dbName, query)

	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return "", fmt.Errorf("query failed: %w", err)
	}
	defer rows.Close()

	// Get column names
	columns, err := rows.Columns()
	if err != nil {
		return "", err
	}

	// Scan all rows
	var results []map[string]any
	for rows.Next() {
		values := make([]any, len(columns))
		valuePtrs := make([]any, len(columns))
		for i := range values {
			valuePtrs[i] = &values[i]
		}

		if err := rows.Scan(valuePtrs...); err != nil {
			return "", err
		}

		row := make(map[string]any)
		for i, col := range columns {
			val := values[i]
			// Convert []byte to string for JSON serialization
			if b, ok := val.([]byte); ok {
				row[col] = string(b)
			} else {
				row[col] = val
			}
		}
		results = append(results, row)
	}

	if err := rows.Err(); err != nil {
		return "", err
	}

	// Limit results for voice output
	if len(results) > 50 {
		results = results[:50]
	}

	jsonBytes, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return "", err
	}

	return string(jsonBytes), nil
}

// GetSchema returns the schema information for a database
func (c *Connector) GetSchema(ctx context.Context, dbName string) (string, error) {
	cfg, ok := c.configs[dbName]
	if !ok {
		return "", fmt.Errorf("database %q not found", dbName)
	}

	switch cfg.Driver {
	case "sqlite":
		return c.getSQLiteSchema(ctx, dbName)
	case "postgres", "postgresql":
		return c.getPostgresSchema(ctx, dbName)
	default:
		return "", fmt.Errorf("schema not supported for driver: %s", cfg.Driver)
	}
}

func (c *Connector) getSQLiteSchema(ctx context.Context, dbName string) (string, error) {
	result, err := c.Query(ctx, dbName, `
		SELECT name, sql FROM sqlite_master
		WHERE type='table' AND name NOT LIKE 'sqlite_%'
		ORDER BY name
	`)
	if err != nil {
		return "", err
	}
	return result, nil
}

func (c *Connector) getPostgresSchema(ctx context.Context, dbName string) (string, error) {
	result, err := c.Query(ctx, dbName, `
		SELECT table_name, column_name, data_type, is_nullable
		FROM information_schema.columns
		WHERE table_schema = 'public'
		ORDER BY table_name, ordinal_position
	`)
	if err != nil {
		return "", err
	}
	return result, nil
}

// ListDatabases returns the names of all connected databases
func (c *Connector) ListDatabases() []string {
	var names []string
	for name := range c.configs {
		names = append(names, name)
	}
	return names
}

// ConnectionCount returns the number of active connections
func (c *Connector) ConnectionCount() int {
	return len(c.connections)
}

// Close closes all database connections
func (c *Connector) Close() {
	for name, db := range c.connections {
		if err := db.Close(); err != nil {
			c.debugLog("Error closing %s: %v", name, err)
		}
	}
	c.connections = nil
}
