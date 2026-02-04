// Package session manages session state and project context for blabber.
package session

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	projectctx "github.com/sulejman/blabber/internal/context"
)

// Manager handles session state and project context
type Manager struct {
	mu           sync.RWMutex
	workDir      string
	projectsDir  string
	project      *ProjectDescription
	isNewProject bool
	debugLog     func(format string, args ...any)
	describer    func(ctx context.Context, prompt string) (string, error) // Optional LLM for project description
}

// Config holds session manager configuration
type Config struct {
	WorkDir      string
	InitialGoals []string
	Debug        bool
}

// NewManager creates a new session manager
func NewManager(cfg Config) (*Manager, error) {
	projectsDir := filepath.Join(os.Getenv("HOME"), ".config", "blabber", "projects")

	m := &Manager{
		workDir:     cfg.WorkDir,
		projectsDir: projectsDir,
		debugLog:    func(format string, args ...any) {}, // no-op
	}

	if cfg.Debug {
		m.debugLog = func(format string, args ...any) {
			fmt.Printf("[session] "+format+"\n", args...)
		}
	}

	// Load or create project description
	project, isNew, err := m.loadOrCreateProject()
	if err != nil {
		m.debugLog("Failed to load project: %v", err)
		// Non-fatal, continue without project context
	} else {
		m.project = project
		m.isNewProject = isNew
		m.debugLog("Project loaded (new=%v): %s", isNew, project.Name)
	}

	// Add initial goals
	for _, goal := range cfg.InitialGoals {
		if goal != "" {
			m.AddGoal(goal)
		}
	}

	return m, nil
}

// IsNewProject returns true if this is the first time running in this folder
func (m *Manager) IsNewProject() bool {
	return m.isNewProject
}

// GetProject returns the project description
func (m *Manager) GetProject() *ProjectDescription {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.project
}

// AddGoal adds a goal to the session (persists to file)
func (m *Manager) AddGoal(goal string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.project == nil {
		return
	}

	goal = strings.TrimSpace(goal)
	if goal == "" {
		return
	}

	// Don't add duplicates
	for _, g := range m.project.Goals {
		if strings.EqualFold(g, goal) {
			return
		}
	}

	m.project.Goals = append(m.project.Goals, goal)
	m.debugLog("Added goal: %s", goal)

	if err := m.project.Save(); err != nil {
		m.debugLog("Failed to save project: %v", err)
	}
}

// RemoveGoal removes a goal by partial match
func (m *Manager) RemoveGoal(partial string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.project == nil {
		return false
	}

	partial = strings.ToLower(strings.TrimSpace(partial))
	if partial == "" {
		return false
	}

	// Find and remove matching goal
	for i, g := range m.project.Goals {
		if strings.Contains(strings.ToLower(g), partial) {
			m.project.Goals = append(m.project.Goals[:i], m.project.Goals[i+1:]...)
			m.debugLog("Removed goal: %s", g)
			if err := m.project.Save(); err != nil {
				m.debugLog("Failed to save project: %v", err)
			}
			return true
		}
	}

	return false
}

// ClearGoals removes all goals
func (m *Manager) ClearGoals() {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.project == nil {
		return
	}

	m.project.Goals = nil
	m.debugLog("Cleared all goals")

	if err := m.project.Save(); err != nil {
		m.debugLog("Failed to save project: %v", err)
	}
}

// GetGoals returns current goals
func (m *Manager) GetGoals() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.project == nil {
		return nil
	}

	return m.project.Goals
}

// ForPrompt returns formatted session context for LLM prompts
func (m *Manager) ForPrompt() string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.project == nil {
		return ""
	}

	return m.project.ForPrompt()
}

// GetProjectSummary returns a brief summary for TTS announcement
func (m *Manager) GetProjectSummary() string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.project == nil {
		return ""
	}

	return m.project.Summary
}

// GetStartupContext returns context for generating startup announcement
// Returns: project info, about section, goals, and whether it's a new project
func (m *Manager) GetStartupContext() (projectInfo, about string, goals []string, isNew bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	isNew = m.isNewProject

	if m.project == nil {
		return "", "", nil, isNew
	}

	// Build project info string
	projectInfo = m.project.Name
	if m.project.Language != "" && m.project.Language != "Unknown" {
		projectInfo += " (" + m.project.Language
		if m.project.Framework != "" {
			projectInfo += "/" + m.project.Framework
		}
		projectInfo += ")"
	}

	about = m.project.About
	goals = m.project.Goals

	return projectInfo, about, goals, isNew
}

// GetProjectForAnalysis returns the full project context for Claude to analyze
func (m *Manager) GetProjectForAnalysis() string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.project == nil {
		return ""
	}

	return m.project.ForPrompt()
}

// RefreshProjectContext re-runs project detection and updates cached context
func (m *Manager) RefreshProjectContext() {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.debugLog("Refreshing project context...")

	// Invalidate context cache
	projectctx.Invalidate(m.workDir)

	// Regenerate context
	ctx, err := projectctx.GetOrCreate(m.workDir)
	if err != nil {
		m.debugLog("Failed to refresh context: %v", err)
		return
	}

	// Update project description with new context info
	if m.project != nil {
		m.project.Language = ctx.Language
		m.project.Framework = ctx.Framework
		m.project.Structure = ctx.Structure
		m.project.KeyFiles = ctx.KeyFiles
		m.project.Summary = generateProjectSummary(m.project)
		if err := m.project.Save(); err != nil {
			m.debugLog("Failed to save refreshed project: %v", err)
		}
	}

	m.debugLog("Project context refreshed")
}

// SetDescriber sets the LLM function for generating project descriptions
func (m *Manager) SetDescriber(fn func(ctx context.Context, prompt string) (string, error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.describer = fn
}

// GenerateDescription uses LLM to generate the About section for new projects
func (m *Manager) GenerateDescription() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.project == nil || m.describer == nil {
		return nil
	}

	// Skip if already has an About section
	if m.project.About != "" {
		return nil
	}

	m.debugLog("Generating project description with LLM...")

	// Build prompt for project description
	var sb strings.Builder
	sb.WriteString("Analyze this project and write a 2-3 sentence description for the 'About' section.\n\n")
	sb.WriteString(fmt.Sprintf("Project: %s\n", m.project.Name))
	sb.WriteString(fmt.Sprintf("Language: %s\n", m.project.Language))
	if m.project.Framework != "" {
		sb.WriteString(fmt.Sprintf("Framework: %s\n", m.project.Framework))
	}
	if len(m.project.Structure) > 0 {
		sb.WriteString(fmt.Sprintf("Structure: %s\n", strings.Join(m.project.Structure, ", ")))
	}
	if len(m.project.KeyFiles) > 0 {
		sb.WriteString(fmt.Sprintf("Key files: %s\n", strings.Join(m.project.KeyFiles, ", ")))
	}
	sb.WriteString("\nRules:\n")
	sb.WriteString("- Output ONLY the description text, nothing else\n")
	sb.WriteString("- 2-3 sentences maximum\n")
	sb.WriteString("- Describe what the project does and its purpose\n")
	sb.WriteString("- No markdown, no quotes, just plain text\n")

	response, err := m.describer(context.Background(), sb.String())
	if err != nil {
		m.debugLog("Failed to generate description: %v", err)
		return err
	}

	response = strings.TrimSpace(response)
	if response != "" {
		m.project.About = response
		m.debugLog("Generated description: %s", response)

		// Save updated project
		if err := m.project.Save(); err != nil {
			m.debugLog("Failed to save project: %v", err)
			return err
		}
	}

	return nil
}

// loadOrCreateProject loads existing project or creates a new one
func (m *Manager) loadOrCreateProject() (*ProjectDescription, bool, error) {
	projectPath := m.projectPath()

	// Try to load existing
	if project, err := LoadProject(projectPath); err == nil {
		m.debugLog("Loaded existing project from: %s", projectPath)
		return project, false, nil
	}

	// Create new project
	m.debugLog("Creating new project at: %s", projectPath)
	project, err := CreateProject(m.workDir, projectPath)
	if err != nil {
		return nil, false, err
	}

	return project, true, nil
}

// projectPath returns the path to the project MD file
func (m *Manager) projectPath() string {
	hash := hashPath(m.workDir)
	return filepath.Join(m.projectsDir, hash+".md")
}

// hashPath creates a filesystem-safe key from a path
func hashPath(path string) string {
	clean := strings.ReplaceAll(path, "/", "_")
	clean = strings.ReplaceAll(clean, ":", "_")
	if len(clean) > 50 {
		clean = clean[len(clean)-50:]
	}
	return clean
}

// Voice command patterns for goal management
var (
	goalSetPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)^my goal is (.+)$`),
		regexp.MustCompile(`(?i)^i'?m working on (.+)$`),
		regexp.MustCompile(`(?i)^set goal (.+)$`),
		regexp.MustCompile(`(?i)^focus on (.+)$`),
		regexp.MustCompile(`(?i)^add goal (.+)$`),
	}

	goalDonePatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)^done with (.+)$`),
		regexp.MustCompile(`(?i)^achieved (.+)$`),
		regexp.MustCompile(`(?i)^finished (.+)$`),
		regexp.MustCompile(`(?i)^completed (.+)$`),
		regexp.MustCompile(`(?i)^remove goal (.+)$`),
	}

	goalClearPattern = regexp.MustCompile(`(?i)^clear (?:all )?goals$`)
	goalListPattern  = regexp.MustCompile(`(?i)^(?:what are my goals|list goals|show goals)$`)

	searchHistoryPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)^search (?:history )?(?:for )?(.+)$`),
		regexp.MustCompile(`(?i)^find (?:in history )?(.+)$`),
		regexp.MustCompile(`(?i)^what did (?:we|I) (?:talk|discuss) about (.+)$`),
	}

	helpPattern   = regexp.MustCompile(`(?i)^(?:help|what can you do|commands|available commands)$`)
	statusPattern = regexp.MustCompile(`(?i)^(?:status|what project|current project|project info)$`)
)

// CommandType represents the type of voice command detected
type CommandType int

const (
	CommandNone CommandType = iota
	CommandSetGoal
	CommandRemoveGoal
	CommandClearGoals
	CommandListGoals
	CommandSearchHistory
	CommandHelp
	CommandStatus
)

// ParseVoiceCommand checks if text is a goal management command
// Returns the command type and extracted argument (if any)
func ParseVoiceCommand(text string) (CommandType, string) {
	text = strings.TrimSpace(text)

	// Check for goal setting
	for _, pattern := range goalSetPatterns {
		if matches := pattern.FindStringSubmatch(text); len(matches) > 1 {
			return CommandSetGoal, strings.TrimSpace(matches[1])
		}
	}

	// Check for goal completion
	for _, pattern := range goalDonePatterns {
		if matches := pattern.FindStringSubmatch(text); len(matches) > 1 {
			return CommandRemoveGoal, strings.TrimSpace(matches[1])
		}
	}

	// Check for clear goals
	if goalClearPattern.MatchString(text) {
		return CommandClearGoals, ""
	}

	// Check for list goals
	if goalListPattern.MatchString(text) {
		return CommandListGoals, ""
	}

	// Check for search history
	for _, pattern := range searchHistoryPatterns {
		if matches := pattern.FindStringSubmatch(text); len(matches) > 1 {
			return CommandSearchHistory, strings.TrimSpace(matches[1])
		}
	}

	// Check for help
	if helpPattern.MatchString(text) {
		return CommandHelp, ""
	}

	// Check for status
	if statusPattern.MatchString(text) {
		return CommandStatus, ""
	}

	return CommandNone, ""
}
