package linter

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// ElixirLinter uses mix compile and credo for analysis
type ElixirLinter struct {
	hasMix   bool
	hasCredo bool
}

// NewElixirLinter creates a new Elixir linter
func NewElixirLinter() *ElixirLinter {
	return &ElixirLinter{}
}

func (l *ElixirLinter) Name() string {
	return "elixir"
}

func (l *ElixirLinter) Supports(filePath string) bool {
	ext := filepath.Ext(filePath)
	return ext == ".ex" || ext == ".exs"
}

func (l *ElixirLinter) Available() bool {
	// Check for mix
	_, err := exec.LookPath("mix")
	l.hasMix = err == nil
	return l.hasMix
}

func (l *ElixirLinter) Analyze(ctx context.Context, filePath string, content []byte) ([]Issue, error) {
	// Find mix project root
	projectRoot := findMixProject(filepath.Dir(filePath))
	if projectRoot == "" {
		return nil, nil // Not in a mix project
	}

	var issues []Issue

	// Run mix compile
	compileIssues := l.runMixCompile(ctx, projectRoot, filePath)
	issues = append(issues, compileIssues...)

	// Check if credo is available and run it
	if l.checkCredo(ctx, projectRoot) {
		credoIssues := l.runCredo(ctx, projectRoot, filePath)
		issues = append(issues, credoIssues...)
	}

	return issues, nil
}

func (l *ElixirLinter) runMixCompile(ctx context.Context, projectRoot, targetFile string) []Issue {
	cmd := exec.CommandContext(ctx, "mix", "compile", "--warnings-as-errors", "--force")
	cmd.Dir = projectRoot

	output, _ := cmd.CombinedOutput()
	return l.parseCompileOutput(string(output), targetFile)
}

func (l *ElixirLinter) checkCredo(ctx context.Context, projectRoot string) bool {
	// Check if credo is in deps
	cmd := exec.CommandContext(ctx, "mix", "deps", "--all")
	cmd.Dir = projectRoot

	output, _ := cmd.Output()
	return strings.Contains(string(output), "credo")
}

func (l *ElixirLinter) runCredo(ctx context.Context, projectRoot, targetFile string) []Issue {
	// Run credo on specific file
	relPath, _ := filepath.Rel(projectRoot, targetFile)
	cmd := exec.CommandContext(ctx, "mix", "credo", "--strict", "--format", "flycheck", relPath)
	cmd.Dir = projectRoot

	output, _ := cmd.CombinedOutput()
	return l.parseCredoOutput(string(output), targetFile)
}

// Regex patterns for Elixir errors
var (
	// Compile error: ** (CompileError) file.ex:10: message
	elixirCompileErrorRegex = regexp.MustCompile(`\*\*\s*\((\w+)\)\s*(.+?):(\d+):\s*(.+)`)
	// Warning: file.ex:10:5: message
	elixirWarningRegex = regexp.MustCompile(`^warning:\s*(.+)$`)
	// Location line: file.ex:10:5
	elixirLocationRegex = regexp.MustCompile(`^\s+(.+?):(\d+)(?::(\d+))?`)
)

func (l *ElixirLinter) parseCompileOutput(output, targetFile string) []Issue {
	var issues []Issue
	lines := strings.Split(output, "\n")

	for i, line := range lines {
		// Check for compile errors
		if matches := elixirCompileErrorRegex.FindStringSubmatch(line); len(matches) == 5 {
			errorType := matches[1]
			file := matches[2]
			lineNum, _ := strconv.Atoi(matches[3])
			message := matches[4]

			// Only include issues for target file
			if !strings.HasSuffix(file, filepath.Base(targetFile)) {
				continue
			}

			severity := SeverityError
			category := CategorySyntax
			if errorType == "TokenMissingError" || errorType == "SyntaxError" {
				category = CategorySyntax
			}

			issues = append(issues, Issue{
				Severity: severity,
				Category: category,
				FilePath: file,
				Line:     lineNum,
				Message:  message,
				RuleID:   errorType,
			})
		}

		// Check for warnings (usually followed by location on next line)
		if matches := elixirWarningRegex.FindStringSubmatch(line); len(matches) == 2 {
			message := matches[1]

			// Try to find location on next line
			if i+1 < len(lines) {
				if locMatches := elixirLocationRegex.FindStringSubmatch(lines[i+1]); len(locMatches) >= 3 {
					file := locMatches[1]
					lineNum, _ := strconv.Atoi(locMatches[2])

					// Only include issues for target file
					if strings.HasSuffix(file, filepath.Base(targetFile)) {
						col := 0
						if len(locMatches) >= 4 && locMatches[3] != "" {
							col, _ = strconv.Atoi(locMatches[3])
						}

						issues = append(issues, Issue{
							Severity: SeverityWarning,
							Category: CategoryStyle,
							FilePath: file,
							Line:     lineNum,
							Column:   col,
							Message:  message,
						})
					}
				}
			}
		}
	}

	return issues
}

// Credo flycheck format: file:line:col: severity: message
var credoRegex = regexp.MustCompile(`^(.+?):(\d+)(?::(\d+))?:\s*(\w):\s*(.+)$`)

func (l *ElixirLinter) parseCredoOutput(output, targetFile string) []Issue {
	var issues []Issue

	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		matches := credoRegex.FindStringSubmatch(line)
		if len(matches) < 6 {
			continue
		}

		file := matches[1]
		lineNum, _ := strconv.Atoi(matches[2])
		col := 0
		if matches[3] != "" {
			col, _ = strconv.Atoi(matches[3])
		}
		severityChar := matches[4]
		message := matches[5]

		// Map credo severity characters
		severity := SeverityInfo
		switch severityChar {
		case "F", "C": // Fatal, Consistency
			severity = SeverityError
		case "W": // Warning
			severity = SeverityWarning
		case "R": // Refactor
			severity = SeverityInfo
		}

		issues = append(issues, Issue{
			Severity: severity,
			Category: CategoryStyle,
			FilePath: file,
			Line:     lineNum,
			Column:   col,
			Message:  message,
			RuleID:   "credo",
		})
	}

	return issues
}

func findMixProject(dir string) string {
	for {
		mixPath := filepath.Join(dir, "mix.exs")
		if _, err := os.Stat(mixPath); err == nil {
			return dir
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
