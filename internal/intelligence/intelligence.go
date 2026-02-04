package intelligence

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	projectctx "github.com/sulejman/blabber/internal/context"
)

// getEnvWithoutAPIKey returns environment variables without ANTHROPIC_API_KEY
// This forces Claude CLI to use OAuth subscription instead of API credits
func getEnvWithoutAPIKey() []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "ANTHROPIC_API_KEY=") {
			env = append(env, e)
		}
	}
	return env
}

// Config holds settings for intelligent analysis
type Config struct {
	Enabled     bool   `json:"enabled"`
	Model       string `json:"model"`        // Default model: "haiku", "sonnet", "opus"
	QuickModel  string `json:"quick_model"`  // Fast tasks: file changes, startup (default: same as Model)
	DeepModel   string `json:"deep_model"`   // Complex tasks: voice, clipboard, image (default: same as Model)
	TimeoutSecs int    `json:"timeout_secs"` // Max time to wait for response
	MaxBudget   string `json:"max_budget"`   // e.g., "0.01" for $0.01 per call
	Debug       bool   `json:"debug"`        // Enable debug logging
}

// ResolveQuickModel returns the model to use for fast tasks (file changes, startup).
func (c Config) ResolveQuickModel() string {
	if c.QuickModel != "" {
		return c.QuickModel
	}
	return c.Model
}

// ResolveDeepModel returns the model to use for complex tasks (voice, clipboard, image).
func (c Config) ResolveDeepModel() string {
	if c.DeepModel != "" {
		return c.DeepModel
	}
	return c.Model
}

// DefaultConfig returns sensible defaults
func DefaultConfig() Config {
	return Config{
		Enabled:     true,
		Model:       "sonnet", // Default model for all tasks
		QuickModel:  "haiku",  // Fast model for file-change feedback
		DeepModel:   "opus",   // Capable model for voice, clipboard, image analysis
		TimeoutSecs: 30,       // Allow time for complex analysis
		MaxBudget:   "",       // Empty = no limit (uses Claude Code subscription)
	}
}

// Analyzer provides intelligent analysis using Claude Code CLI
type Analyzer struct {
	config     Config
	workDir    string // project directory for Claude CLI context
	projectCtx *projectctx.ProjectContext
	cache      *ResponseCache
	debugLog   func(format string, args ...any)
}

// New creates a new intelligent analyzer
func New(cfg Config, workDir string) (*Analyzer, error) {
	a := &Analyzer{
		config:  cfg,
		workDir: workDir,
		cache:   NewResponseCache(5 * time.Minute),
	}

	// Set up debug logger
	if cfg.Debug {
		a.debugLog = func(format string, args ...any) {
			fmt.Printf("[DEBUG:intelligence] "+format+"\n", args...)
		}
		// Also enable context package debug logging
		projectctx.SetDebugLogger(func(format string, args ...any) {
			fmt.Printf("[DEBUG:context] "+format+"\n", args...)
		})
	} else {
		a.debugLog = func(format string, args ...any) {} // no-op
	}

	a.debugLog("Initializing intelligence analyzer")
	a.debugLog("  Model: %s, Timeout: %ds, MaxBudget: %s", cfg.Model, cfg.TimeoutSecs, cfg.MaxBudget)
	a.debugLog("  Tools: Read, Grep, Glob (bypassPermissions)")

	// Load or generate project context
	if workDir != "" {
		a.debugLog("Loading project context for: %s", workDir)
		ctx, err := projectctx.GetOrCreate(workDir)
		if err != nil {
			// Non-fatal, continue without context
			a.debugLog("Warning: failed to get project context: %v", err)
			fmt.Printf("warning: failed to get project context: %v\n", err)
		} else {
			a.projectCtx = ctx
			a.debugLog("Project context loaded:")
			a.debugLog("  Language: %s", ctx.Language)
			a.debugLog("  Framework: %s", ctx.Framework)
			a.debugLog("  Structure: %v", ctx.Structure)
			a.debugLog("  Key files: %v", ctx.KeyFiles)
		}
	}

	return a, nil
}

// AnalyzeImage analyzes a screenshot/image and returns voice-friendly description.
// conversationCtx is optional prior conversation history to help chain interactions.
func (a *Analyzer) AnalyzeImage(ctx context.Context, imagePath string, conversationCtx string) (string, error) {
	if !a.config.Enabled {
		return "", fmt.Errorf("intelligence disabled")
	}

	a.debugLog("Analyzing image: %s", imagePath)

	// Build prompt that tells Claude to read the image
	var sb strings.Builder

	// Add conversation history first so the model sees prior context
	if conversationCtx != "" {
		sb.WriteString(conversationCtx)
	}

	// Add project context if available
	if a.projectCtx != nil {
		sb.WriteString(a.projectCtx.ForPrompt())
		sb.WriteString("\n")
	}

	sb.WriteString(fmt.Sprintf("Read and analyze this screenshot: %s\n\n", imagePath))
	sb.WriteString("Describe what you see. If it's code, explain it. If it's an error, explain the cause and fix. If it's a UI, describe what's shown. If the conversation history above is relevant (e.g. user was just discussing this topic), connect your analysis to that context. Be concise but helpful.")

	return a.callClaudeWithImage(ctx, imagePath, sb.String(), a.config.ResolveDeepModel())
}

func (a *Analyzer) callClaudeWithImage(ctx context.Context, imagePath, prompt, model string) (string, error) {
	if model == "" {
		model = a.config.Model
	}
	a.debugLog("=== Calling Claude CLI with image ===")
	a.debugLog("Image: %s, Model: %s", imagePath, model)
	a.debugLog("Timeout: %ds", a.config.TimeoutSecs)

	ctx, cancel := context.WithTimeout(ctx, time.Duration(a.config.TimeoutSecs)*time.Second)
	defer cancel()

	systemPrompt := `Voice feedback for developers analyzing screenshots. Be extremely brief.

RULES:
- 2-3 sentences maximum
- Plain speech only (no markdown, no code blocks, no bullet points)
- No preamble - start with the description directly
- Focus on: what's shown and any issues/solutions

BAD: "Looking at this screenshot, I can see..."
GOOD: "This shows a React component with a missing import. Add 'import useState from react' at the top."`

	args := []string{
		"-p", // Print mode
		"--model", model,
		"--system-prompt", systemPrompt,
		"--max-turns", "10", // Allow multiple turns for complex analysis
		"--permission-mode", "bypassPermissions",
		"--allowedTools", "Read,WebFetch,WebSearch", // Read for image, web tools for lookups
		"--disallowedTools", "mcp__voice-mode__converse,mcp__voice-mode__service", // Don't use voice MCP
	}

	if a.config.MaxBudget != "" {
		args = append(args, "--max-budget-usd", a.config.MaxBudget)
	}

	a.debugLog("Command: claude %s", strings.Join(args, " "))
	a.debugLog("Prompt: %s", prompt)

	cmd := exec.CommandContext(ctx, "claude", args...)
	cmd.Env = getEnvWithoutAPIKey() // Use subscription, not API credits
	if a.workDir != "" {
		cmd.Dir = a.workDir // Run in project directory for file access
	}

	// Pass prompt via stdin to avoid shell escaping issues
	cmd.Stdin = strings.NewReader(prompt)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	startTime := time.Now()
	err := cmd.Run()
	elapsed := time.Since(startTime)

	a.debugLog("Execution time: %v", elapsed)

	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			a.debugLog("ERROR: Timeout after %ds", a.config.TimeoutSecs)
			return "", fmt.Errorf("timeout after %ds", a.config.TimeoutSecs)
		}
		a.debugLog("ERROR: claude failed: %v", err)
		a.debugLog("Stderr: %s", stderr.String())
		return "", fmt.Errorf("claude failed: %v: %s", err, stderr.String())
	}

	result := strings.TrimSpace(stdout.String())
	a.debugLog("Raw response: %s", result)

	result = strings.Trim(result, "\"'")

	if len(result) > 500 {
		if idx := strings.LastIndex(result[:500], ". "); idx > 0 {
			result = result[:idx+1]
		} else {
			result = result[:500]
		}
		a.debugLog("Truncated response to: %s", result)
	}

	a.debugLog("Final response: %s", result)
	return result, nil
}

func (a *Analyzer) callClaude(ctx context.Context, prompt, model string) (string, error) {
	if model == "" {
		model = a.config.Model
	}
	a.debugLog("=== Calling Claude CLI (model: %s) ===", model)
	a.debugLog("Timeout: %ds", a.config.TimeoutSecs)

	ctx, cancel := context.WithTimeout(ctx, time.Duration(a.config.TimeoutSecs)*time.Second)
	defer cancel()

	systemPrompt := `Voice feedback for developers. Be extremely brief.

RULES:
- 1-2 sentences maximum
- Plain speech only (no markdown, no code blocks)
- No preamble - start with the answer directly
- Focus on: what's wrong and how to fix it

BAD: "I see the issue. The function has..."
GOOD: "Missing semicolon on line 5. Add it after the return statement."`

	args := []string{
		"-p", // Print mode
		"--model", model,
		"--system-prompt", systemPrompt,
		"--max-turns", "10", // Allow multiple turns for complex questions
		"--permission-mode", "bypassPermissions",
		"--allowedTools", "Read,Grep,Glob,WebFetch,WebSearch", // File access and web lookups
		"--disallowedTools", "mcp__voice-mode__converse,mcp__voice-mode__service", // Don't use voice MCP
	}

	if a.config.MaxBudget != "" {
		args = append(args, "--max-budget-usd", a.config.MaxBudget)
	}

	a.debugLog("Command: claude %s", strings.Join(args, " "))
	a.debugLog("Prompt length: %d chars", len(prompt))
	if a.config.Debug {
		// Show truncated prompt in debug mode
		truncPrompt := prompt
		if len(truncPrompt) > 500 {
			truncPrompt = truncPrompt[:500] + "...[truncated]"
		}
		a.debugLog("Prompt:\n---\n%s\n---", truncPrompt)
	}

	cmd := exec.CommandContext(ctx, "claude", args...)
	cmd.Env = getEnvWithoutAPIKey() // Use subscription, not API credits
	if a.workDir != "" {
		cmd.Dir = a.workDir // Run in project directory for file access
	}

	// Pass prompt via stdin to avoid shell escaping issues
	cmd.Stdin = strings.NewReader(prompt)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	startTime := time.Now()
	err := cmd.Run()
	elapsed := time.Since(startTime)

	a.debugLog("Execution time: %v", elapsed)

	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			a.debugLog("ERROR: Timeout after %ds", a.config.TimeoutSecs)
			return "", fmt.Errorf("timeout after %ds", a.config.TimeoutSecs)
		}
		a.debugLog("ERROR: claude failed: %v", err)
		a.debugLog("Stderr: %s", stderr.String())
		return "", fmt.Errorf("claude failed: %v: %s", err, stderr.String())
	}

	result := strings.TrimSpace(stdout.String())
	a.debugLog("Raw response: %s", result)

	// Clean up the response - remove any quotes or extra formatting
	result = strings.Trim(result, "\"'")

	// Ensure it's not too long for voice (allow up to ~500 chars / ~3-4 sentences)
	if len(result) > 500 {
		// Find last sentence break
		if idx := strings.LastIndex(result[:500], ". "); idx > 0 {
			result = result[:idx+1]
		} else {
			result = result[:500]
		}
		a.debugLog("Truncated response to: %s", result)
	}

	a.debugLog("Final response: %s", result)
	a.debugLog("=== Claude CLI Complete ===")

	return result, nil
}

// IsAvailable checks if Claude Code CLI is available
func IsAvailable() bool {
	_, err := exec.LookPath("claude")
	return err == nil
}

// QuickCheck does a fast check to see if we should use intelligence
// Returns true if Claude is available and responsive
func QuickCheck() bool {
	if !IsAvailable() {
		return false
	}

	// Quick ping with very short timeout
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "claude", "--version")
	return cmd.Run() == nil
}

// CallClaudeRaw sends a raw prompt to Claude using the default model.
// The provided context controls cancellation - if cancelled, the Claude CLI process is killed.
func (a *Analyzer) CallClaudeRaw(ctx context.Context, prompt string) (string, error) {
	return a.callClaude(ctx, prompt, "")
}

// CallQuick sends a prompt using the fast model (good for file-change feedback).
func (a *Analyzer) CallQuick(ctx context.Context, prompt string) (string, error) {
	return a.callClaude(ctx, prompt, a.config.ResolveQuickModel())
}

// CallDeep sends a prompt using the capable model (good for voice, clipboard, image analysis).
func (a *Analyzer) CallDeep(ctx context.Context, prompt string) (string, error) {
	return a.callClaude(ctx, prompt, a.config.ResolveDeepModel())
}

// CallClaudeWithCache calls Claude with response caching using the quick model.
// Useful for file-change analysis where the same prompt may repeat.
func (a *Analyzer) CallClaudeWithCache(ctx context.Context, prompt string) (string, error) {
	// Check cache first
	if response, ok := a.cache.Get(prompt); ok {
		a.debugLog("Cache hit for prompt (len=%d)", len(prompt))
		return response, nil
	}

	response, err := a.callClaude(ctx, prompt, a.config.ResolveQuickModel())
	if err != nil {
		return "", err
	}

	// Cache the response
	a.cache.Set(prompt, response)
	return response, nil
}
