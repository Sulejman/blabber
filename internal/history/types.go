// Package history provides conversation history storage and retrieval for blabber.
package history

import (
	"fmt"
	"strings"
	"time"
)

// Message represents a single conversation message
type Message struct {
	ID        int64
	SessionID string
	Role      string // "user" or "assistant"
	Content   string
	Source    string // "voice", "clipboard", "file_change", "screenshot"
	FilePath  string // optional file path context
	CreatedAt time.Time
	Compacted bool
	SummaryID *int64 // references summaries(id) if compacted
}

// Summary represents a compacted conversation summary
type Summary struct {
	ID           int64
	SessionID    string
	Content      string    // 2-3 sentence summary
	KeyFacts     []string  // extracted facts
	Decisions    []string  // decisions made
	MessageCount int       // number of messages summarized
	StartTime    time.Time // earliest message time
	EndTime      time.Time // latest message time
	CreatedAt    time.Time
}

// Config holds history store configuration
type Config struct {
	DBPath               string        // path to history.db
	RecentMessageLimit   int           // how many recent messages to include (default: 20)
	CompactionThreshold  time.Duration // messages older than this get summarized (default: 1 hour)
	CompactionInterval   time.Duration // how often to run compaction (default: 15 minutes)
	RetentionDays        int           // delete messages older than this (default: 7)
	MaxMessagesPerSession int          // max messages before forced compaction (default: 1000)
}

// DefaultConfig returns sensible defaults
func DefaultConfig() Config {
	return Config{
		DBPath:                "", // set by caller based on config dir
		RecentMessageLimit:    20,
		CompactionThreshold:   time.Hour,
		CompactionInterval:    15 * time.Minute,
		RetentionDays:         7,
		MaxMessagesPerSession: 1000,
	}
}

// ConversationContext holds the context to include in prompts
type ConversationContext struct {
	Summaries      []Summary
	RecentMessages []Message
}

// ForPrompt formats the conversation context for inclusion in LLM prompts
func (c *ConversationContext) ForPrompt() string {
	if len(c.Summaries) == 0 && len(c.RecentMessages) == 0 {
		return ""
	}

	var sb strings.Builder

	// Add summaries first (older context)
	if len(c.Summaries) > 0 {
		sb.WriteString("Previous context:\n")
		for _, s := range c.Summaries {
			sb.WriteString(fmt.Sprintf("- %s", s.Content))
			if len(s.KeyFacts) > 0 {
				sb.WriteString(fmt.Sprintf(" Key facts: %s.", strings.Join(s.KeyFacts, "; ")))
			}
			if len(s.Decisions) > 0 {
				sb.WriteString(fmt.Sprintf(" Decisions: %s.", strings.Join(s.Decisions, "; ")))
			}
			sb.WriteString("\n")
		}
		sb.WriteString("\n")
	}

	// Add recent messages
	if len(c.RecentMessages) > 0 {
		sb.WriteString("Recent conversation:\n")
		for _, m := range c.RecentMessages {
			role := "User"
			if m.Role == "assistant" {
				role = "Assistant"
			}
			// Truncate very long messages
			content := m.Content
			if len(content) > 500 {
				content = content[:500] + "..."
			}
			sb.WriteString(fmt.Sprintf("%s: %s\n", role, content))
		}
		sb.WriteString("\n")
	}

	return sb.String()
}

// Summarizer is an interface for summarizing messages
// This allows the history package to use the LLM without importing it directly
type Summarizer interface {
	Summarize(messages []Message) (*Summary, error)
}
