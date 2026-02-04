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

// TypeScriptLinter uses tsc for type checking
type TypeScriptLinter struct {
	hasTsc bool
}

// NewTypeScriptLinter creates a new TypeScript linter
func NewTypeScriptLinter() *TypeScriptLinter {
	return &TypeScriptLinter{}
}

func (l *TypeScriptLinter) Name() string {
	return "typescript"
}

func (l *TypeScriptLinter) Supports(filePath string) bool {
	ext := filepath.Ext(filePath)
	return ext == ".ts" || ext == ".tsx" || ext == ".js" || ext == ".jsx"
}

func (l *TypeScriptLinter) Available() bool {
	// Check for tsc
	_, err := exec.LookPath("tsc")
	l.hasTsc = err == nil
	return l.hasTsc
}

func (l *TypeScriptLinter) Analyze(ctx context.Context, filePath string, content []byte) ([]Issue, error) {
	dir := filepath.Dir(filePath)

	// Try to find tsconfig.json by walking up
	tsconfigDir := findTsConfig(dir)
	if tsconfigDir == "" {
		// No tsconfig, try to run tsc on single file
		return l.analyzeFile(ctx, filePath)
	}

	// Run tsc --noEmit on the project
	return l.analyzeProject(ctx, tsconfigDir, filePath)
}

func (l *TypeScriptLinter) analyzeFile(ctx context.Context, filePath string) ([]Issue, error) {
	cmd := exec.CommandContext(ctx, "tsc", "--noEmit", "--pretty", "false", filePath)

	output, _ := cmd.CombinedOutput()
	return l.parseOutput(string(output), filePath), nil
}

func (l *TypeScriptLinter) analyzeProject(ctx context.Context, tsconfigDir, targetFile string) ([]Issue, error) {
	cmd := exec.CommandContext(ctx, "tsc", "--noEmit", "--pretty", "false")
	cmd.Dir = tsconfigDir

	output, _ := cmd.CombinedOutput()
	return l.parseOutput(string(output), targetFile), nil
}

// Regex for tsc output: file(line,col): error TS1234: message
var tscErrorRegex = regexp.MustCompile(`^(.+?)\((\d+),(\d+)\):\s*(error|warning)\s+TS(\d+):\s*(.+)$`)

func (l *TypeScriptLinter) parseOutput(output, targetFile string) []Issue {
	var issues []Issue

	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		matches := tscErrorRegex.FindStringSubmatch(line)
		if len(matches) != 7 {
			continue
		}

		file := matches[1]
		lineNum, _ := strconv.Atoi(matches[2])
		col, _ := strconv.Atoi(matches[3])
		severityStr := matches[4]
		tsCode := matches[5]
		message := matches[6]

		// Only include issues for the target file
		if !strings.HasSuffix(file, filepath.Base(targetFile)) &&
			!strings.Contains(file, targetFile) {
			continue
		}

		severity := SeverityError
		if severityStr == "warning" {
			severity = SeverityWarning
		}

		issues = append(issues, Issue{
			Severity: severity,
			Category: CategoryType,
			FilePath: file,
			Line:     lineNum,
			Column:   col,
			Message:  message,
			RuleID:   "TS" + tsCode,
		})
	}

	return issues
}

func findTsConfig(dir string) string {
	for {
		tsconfigPath := filepath.Join(dir, "tsconfig.json")
		if _, err := os.Stat(tsconfigPath); err == nil {
			return dir
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
