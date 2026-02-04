package history

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// CompactionConfig holds configuration for the compaction worker
type CompactionConfig struct {
	Threshold time.Duration // Messages older than this get compacted
	Interval  time.Duration // How often to run compaction
	BatchSize int           // Max messages per summary
	PruneAge  time.Duration // Delete summaries older than this
}

// DefaultCompactionConfig returns sensible defaults
func DefaultCompactionConfig() CompactionConfig {
	return CompactionConfig{
		Threshold: time.Hour,
		Interval:  15 * time.Minute,
		BatchSize: 50,
		PruneAge:  7 * 24 * time.Hour, // 7 days
	}
}

// StartCompactionWorker starts a background goroutine that periodically compacts old messages
func (s *Store) StartCompactionWorker(ctx context.Context, summarizer Summarizer, cfg CompactionConfig) {
	go func() {
		s.debugLog("Compaction worker started (interval=%v, threshold=%v)", cfg.Interval, cfg.Threshold)

		// Run once at startup (after a short delay)
		time.Sleep(30 * time.Second)
		if ctx.Err() == nil {
			s.runCompaction(ctx, summarizer, cfg)
		}

		// Then run periodically
		ticker := time.NewTicker(cfg.Interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				s.debugLog("Compaction worker stopped")
				return
			case <-ticker.C:
				s.runCompaction(ctx, summarizer, cfg)
			}
		}
	}()
}

// runCompaction performs one compaction cycle
func (s *Store) runCompaction(ctx context.Context, summarizer Summarizer, cfg CompactionConfig) {
	s.debugLog("Running compaction cycle")

	// Get all sessions with uncompacted messages
	sessionIDs, err := s.GetDistinctSessionIDs(ctx)
	if err != nil {
		s.debugLog("Error getting session IDs: %v", err)
		return
	}

	s.debugLog("Found %d sessions to check", len(sessionIDs))

	for _, sessionID := range sessionIDs {
		if ctx.Err() != nil {
			return
		}

		if err := s.compactSession(ctx, sessionID, summarizer, cfg); err != nil {
			s.debugLog("Error compacting session %s: %v", sessionID, err)
		}
	}

	// Prune old summaries
	if cfg.PruneAge > 0 {
		count, err := s.PruneOldSummaries(ctx, cfg.PruneAge)
		if err != nil {
			s.debugLog("Error pruning old summaries: %v", err)
		} else if count > 0 {
			s.debugLog("Pruned %d old summaries", count)
		}
	}
}

// compactSession compacts messages for a single session
func (s *Store) compactSession(ctx context.Context, sessionID string, summarizer Summarizer, cfg CompactionConfig) error {
	// Get messages to compact
	messages, err := s.GetMessagesForCompaction(ctx, sessionID, cfg.Threshold, cfg.BatchSize)
	if err != nil {
		return fmt.Errorf("failed to get messages: %w", err)
	}

	if len(messages) < 4 { // Need at least 2 exchanges to summarize
		return nil
	}

	s.debugLog("Compacting %d messages for session %s", len(messages), sessionID)

	// Generate summary using the provided summarizer
	summary, err := summarizer.Summarize(messages)
	if err != nil {
		return fmt.Errorf("failed to summarize: %w", err)
	}

	// Save summary and mark messages as compacted
	messageIDs := make([]int64, len(messages))
	for i, m := range messages {
		messageIDs[i] = m.ID
	}

	if err := s.SaveSummary(ctx, summary, messageIDs); err != nil {
		return fmt.Errorf("failed to save summary: %w", err)
	}

	s.debugLog("Compacted %d messages into summary", len(messages))
	return nil
}

// LLMSummarizer uses an LLM to summarize messages
type LLMSummarizer struct {
	callLLM        func(ctx context.Context, prompt string) (string, error)
	projectContext string // optional project context to include in summaries
	debugLog       func(format string, args ...any)
}

// NewLLMSummarizer creates a new LLM-based summarizer
func NewLLMSummarizer(callFn func(ctx context.Context, prompt string) (string, error)) *LLMSummarizer {
	return &LLMSummarizer{
		callLLM:  callFn,
		debugLog: func(format string, args ...any) {},
	}
}

// SetProjectContext sets the project context to include in summaries
func (l *LLMSummarizer) SetProjectContext(ctx string) {
	l.projectContext = ctx
}

// SetDebugLogger sets a debug logging function
func (l *LLMSummarizer) SetDebugLogger(fn func(format string, args ...any)) {
	l.debugLog = fn
}

// Summarize generates a summary of the given messages
func (l *LLMSummarizer) Summarize(messages []Message) (*Summary, error) {
	if len(messages) == 0 {
		return nil, fmt.Errorf("no messages to summarize")
	}

	// Build prompt for summarization
	var sb strings.Builder

	// Include project context if available
	if l.projectContext != "" {
		sb.WriteString(l.projectContext)
		sb.WriteString("\n\n")
	}

	sb.WriteString("Summarize this conversation for future context. Extract key information.\n\n")
	sb.WriteString("Conversation:\n")

	for _, m := range messages {
		role := "User"
		if m.Role == "assistant" {
			role = "Assistant"
		}
		content := m.Content
		if len(content) > 300 {
			content = content[:300] + "..."
		}
		sb.WriteString(fmt.Sprintf("%s: %s\n", role, content))
	}

	sb.WriteString("\n")
	sb.WriteString("Provide a response in this exact format:\n")
	sb.WriteString("SUMMARY: [2-3 sentences summarizing the conversation]\n")
	sb.WriteString("KEY_FACTS: [comma-separated list of important facts, or NONE]\n")
	sb.WriteString("DECISIONS: [comma-separated list of decisions made, or NONE]\n")

	prompt := sb.String()
	l.debugLog("Summarization prompt length: %d", len(prompt))

	response, err := l.callLLM(context.Background(), prompt)
	if err != nil {
		return nil, fmt.Errorf("LLM call failed: %w", err)
	}

	// Parse response
	summary := &Summary{
		SessionID:    messages[0].SessionID,
		MessageCount: len(messages),
		StartTime:    messages[0].CreatedAt,
		EndTime:      messages[len(messages)-1].CreatedAt,
	}

	// Parse SUMMARY line
	if idx := strings.Index(response, "SUMMARY:"); idx >= 0 {
		line := response[idx+8:]
		if endIdx := strings.Index(line, "\n"); endIdx > 0 {
			summary.Content = strings.TrimSpace(line[:endIdx])
		} else {
			summary.Content = strings.TrimSpace(line)
		}
	} else {
		// Fallback: use whole response as summary
		summary.Content = response
		if len(summary.Content) > 300 {
			summary.Content = summary.Content[:300]
		}
	}

	// Parse KEY_FACTS line
	if idx := strings.Index(response, "KEY_FACTS:"); idx >= 0 {
		line := response[idx+10:]
		if endIdx := strings.Index(line, "\n"); endIdx > 0 {
			line = line[:endIdx]
		}
		line = strings.TrimSpace(line)
		if line != "" && strings.ToUpper(line) != "NONE" {
			facts := strings.Split(line, ",")
			for _, f := range facts {
				f = strings.TrimSpace(f)
				if f != "" {
					summary.KeyFacts = append(summary.KeyFacts, f)
				}
			}
		}
	}

	// Parse DECISIONS line
	if idx := strings.Index(response, "DECISIONS:"); idx >= 0 {
		line := response[idx+10:]
		if endIdx := strings.Index(line, "\n"); endIdx > 0 {
			line = line[:endIdx]
		}
		line = strings.TrimSpace(line)
		if line != "" && strings.ToUpper(line) != "NONE" {
			decisions := strings.Split(line, ",")
			for _, d := range decisions {
				d = strings.TrimSpace(d)
				if d != "" {
					summary.Decisions = append(summary.Decisions, d)
				}
			}
		}
	}

	l.debugLog("Generated summary: %s", summary.Content)
	l.debugLog("  Key facts: %v", summary.KeyFacts)
	l.debugLog("  Decisions: %v", summary.Decisions)

	return summary, nil
}
