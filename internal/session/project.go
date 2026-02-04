package session

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	projectctx "github.com/sulejman/blabber/internal/context"
)

// ProjectDescription holds the project context from the MD file
type ProjectDescription struct {
	Path      string    // Path to the MD file
	Name      string    // Project name
	Language  string    // Detected language
	Framework string    // Detected framework
	Structure []string  // Directory structure
	KeyFiles  []string  // Important files
	About     string    // User-editable about section
	Goals     []string  // Active goals (persisted)
	Context   string    // Additional context notes
	Summary   string    // Brief summary for TTS
	CreatedAt time.Time // When first created
}

// LoadProject loads a project description from an MD file
func LoadProject(path string) (*ProjectDescription, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	return parseProjectMD(path, string(data))
}

// CreateProject creates a new project description file
func CreateProject(workDir, path string) (*ProjectDescription, error) {
	// Ensure directory exists
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, fmt.Errorf("failed to create projects directory: %w", err)
	}

	// Get project context from existing context package
	ctx, err := projectctx.GetOrCreate(workDir)
	if err != nil {
		// Create minimal context if detection fails
		ctx = &projectctx.ProjectContext{
			RootPath: workDir,
			Language: "Unknown",
		}
	}

	project := &ProjectDescription{
		Path:      path,
		Name:      filepath.Base(workDir),
		Language:  ctx.Language,
		Framework: ctx.Framework,
		Structure: ctx.Structure,
		KeyFiles:  ctx.KeyFiles,
		CreatedAt: time.Now(),
	}

	// Generate summary
	project.Summary = generateProjectSummary(project)

	// Save to file
	if err := project.Save(); err != nil {
		return nil, err
	}

	return project, nil
}

// Save writes the project description to the MD file
func (p *ProjectDescription) Save() error {
	content := p.toMarkdown()
	return os.WriteFile(p.Path, []byte(content), 0644)
}

// ForPrompt returns formatted context for LLM prompts
func (p *ProjectDescription) ForPrompt() string {
	var sb strings.Builder

	// Project header
	sb.WriteString(fmt.Sprintf("Project: %s", p.Name))
	if p.Language != "" && p.Language != "Unknown" {
		sb.WriteString(fmt.Sprintf(" (%s", p.Language))
		if p.Framework != "" {
			sb.WriteString(fmt.Sprintf("/%s", p.Framework))
		}
		sb.WriteString(")")
	}
	sb.WriteString("\n")

	// About section
	if p.About != "" {
		sb.WriteString(fmt.Sprintf("About: %s\n", p.About))
	}

	// Active goals
	if len(p.Goals) > 0 {
		sb.WriteString("Current goals:\n")
		for _, g := range p.Goals {
			sb.WriteString(fmt.Sprintf("- %s\n", g))
		}
	}

	// Additional context
	if p.Context != "" {
		sb.WriteString(fmt.Sprintf("Context: %s\n", p.Context))
	}

	return sb.String()
}

// toMarkdown generates the MD file content
func (p *ProjectDescription) toMarkdown() string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("# Project: %s\n\n", p.Name))
	sb.WriteString(fmt.Sprintf("> Auto-generated on %s. Edit sections below to help your AI assistant.\n\n", p.CreatedAt.Format("2006-01-02")))

	// Summary section
	sb.WriteString("## Summary\n")
	sb.WriteString(fmt.Sprintf("- **Language**: %s\n", p.Language))
	if p.Framework != "" {
		sb.WriteString(fmt.Sprintf("- **Framework**: %s\n", p.Framework))
	}
	if len(p.Structure) > 0 {
		// Show only top 5 directories
		dirs := p.Structure
		if len(dirs) > 5 {
			dirs = dirs[:5]
		}
		sb.WriteString(fmt.Sprintf("- **Structure**: %s\n", strings.Join(dirs, ", ")))
	}
	if len(p.KeyFiles) > 0 {
		sb.WriteString(fmt.Sprintf("- **Key Files**: %s\n", strings.Join(p.KeyFiles, ", ")))
	}
	sb.WriteString("\n")

	// About section
	sb.WriteString("## About This Project\n")
	sb.WriteString("<!-- Describe what this project does in 2-3 sentences -->\n")
	if p.About != "" {
		sb.WriteString(p.About + "\n")
	}
	sb.WriteString("\n")

	// Active goals section
	sb.WriteString("## Active Goals\n")
	sb.WriteString("<!-- Managed by blabber - use voice commands to add/remove goals -->\n")
	for _, g := range p.Goals {
		sb.WriteString(fmt.Sprintf("- %s\n", g))
	}
	sb.WriteString("\n")

	// Context section
	sb.WriteString("## Important Context\n")
	sb.WriteString("<!-- Any background info the AI should know -->\n")
	if p.Context != "" {
		sb.WriteString(p.Context + "\n")
	}
	sb.WriteString("\n")

	return sb.String()
}

// parseProjectMD parses an MD file into a ProjectDescription
func parseProjectMD(path, content string) (*ProjectDescription, error) {
	p := &ProjectDescription{
		Path: path,
	}

	lines := strings.Split(content, "\n")
	var currentSection string
	var sectionContent strings.Builder

	flushSection := func() {
		text := strings.TrimSpace(sectionContent.String())
		switch currentSection {
		case "about":
			p.About = text
		case "goals":
			p.Goals = parseGoalsList(text)
		case "context":
			p.Context = text
		}
		sectionContent.Reset()
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		// Parse project name from title
		if strings.HasPrefix(trimmed, "# Project:") {
			p.Name = strings.TrimSpace(strings.TrimPrefix(trimmed, "# Project:"))
			continue
		}

		// Detect section headers
		if strings.HasPrefix(trimmed, "## ") {
			flushSection()
			header := strings.ToLower(strings.TrimPrefix(trimmed, "## "))
			if strings.Contains(header, "about") {
				currentSection = "about"
			} else if strings.Contains(header, "goal") {
				currentSection = "goals"
			} else if strings.Contains(header, "context") {
				currentSection = "context"
			} else if strings.Contains(header, "summary") {
				currentSection = "summary"
			} else {
				currentSection = ""
			}
			continue
		}

		// Skip HTML comments
		if strings.HasPrefix(trimmed, "<!--") {
			continue
		}

		// Skip the auto-generated note
		if strings.HasPrefix(trimmed, ">") {
			continue
		}

		// Parse summary section inline
		if currentSection == "summary" {
			if strings.HasPrefix(trimmed, "- **Language**:") {
				p.Language = strings.TrimSpace(strings.TrimPrefix(trimmed, "- **Language**:"))
			} else if strings.HasPrefix(trimmed, "- **Framework**:") {
				p.Framework = strings.TrimSpace(strings.TrimPrefix(trimmed, "- **Framework**:"))
			}
			continue
		}

		// Accumulate section content
		if currentSection != "" && trimmed != "" {
			sectionContent.WriteString(line + "\n")
		}
	}

	flushSection()

	// Generate summary if we have enough info
	p.Summary = generateProjectSummary(p)

	return p, nil
}

// parseGoalsList extracts goals from markdown list
func parseGoalsList(text string) []string {
	var goals []string
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "- ") {
			goal := strings.TrimSpace(strings.TrimPrefix(line, "- "))
			if goal != "" {
				goals = append(goals, goal)
			}
		}
	}
	return goals
}

// generateProjectSummary creates a brief summary for TTS
func generateProjectSummary(p *ProjectDescription) string {
	var parts []string

	if p.Language != "" && p.Language != "Unknown" {
		parts = append(parts, p.Language)
	}

	if p.Framework != "" {
		parts = append(parts, p.Framework)
	}

	parts = append(parts, "project")

	if p.Name != "" {
		return fmt.Sprintf("%s %s", p.Name, strings.Join(parts, " "))
	}

	return strings.Join(parts, " ")
}
