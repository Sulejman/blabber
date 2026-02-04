package linter

import (
	"context"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// GoLinter uses go build and go vet for analysis
type GoLinter struct {
	hasGo bool
}

// NewGoLinter creates a new Go linter
func NewGoLinter() *GoLinter {
	return &GoLinter{}
}

func (l *GoLinter) Name() string {
	return "go"
}

func (l *GoLinter) Supports(filePath string) bool {
	return filepath.Ext(filePath) == ".go"
}

func (l *GoLinter) Available() bool {
	_, err := exec.LookPath("go")
	l.hasGo = err == nil
	return l.hasGo
}

func (l *GoLinter) Analyze(ctx context.Context, filePath string, content []byte) ([]Issue, error) {
	dir := filepath.Dir(filePath)
	var issues []Issue

	// Run go build to check for compile errors
	buildIssues := l.runGoBuild(ctx, dir, filePath)
	issues = append(issues, buildIssues...)

	// If there are compile errors, skip vet
	if len(buildIssues) > 0 {
		return issues, nil
	}

	// Run go vet for additional checks
	vetIssues := l.runGoVet(ctx, dir, filePath)
	issues = append(issues, vetIssues...)

	return issues, nil
}

func (l *GoLinter) runGoBuild(ctx context.Context, dir, targetFile string) []Issue {
	// Build only the specific package
	cmd := exec.CommandContext(ctx, "go", "build", "-o", "/dev/null", "./...")
	cmd.Dir = dir

	output, _ := cmd.CombinedOutput()
	return l.parseGoErrors(string(output), targetFile)
}

func (l *GoLinter) runGoVet(ctx context.Context, dir, targetFile string) []Issue {
	cmd := exec.CommandContext(ctx, "go", "vet", "./...")
	cmd.Dir = dir

	output, _ := cmd.CombinedOutput()
	issues := l.parseGoErrors(string(output), targetFile)

	// Mark vet issues as warnings unless they're about unreachable code etc.
	for i := range issues {
		if issues[i].Severity == SeverityError {
			issues[i].Severity = SeverityWarning
		}
	}

	return issues
}

// Regex patterns for Go error messages
var (
	// Standard Go error: file.go:line:col: message
	goErrorRegex = regexp.MustCompile(`^(.+?\.go):(\d+):(\d+):\s*(.+)$`)
	// Go error without column: file.go:line: message
	goErrorNoColRegex = regexp.MustCompile(`^(.+?\.go):(\d+):\s*(.+)$`)
)

func (l *GoLinter) parseGoErrors(output, targetFile string) []Issue {
	var issues []Issue

	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		var issue *Issue

		// Try full format with column
		if matches := goErrorRegex.FindStringSubmatch(line); len(matches) == 5 {
			lineNum, _ := strconv.Atoi(matches[2])
			col, _ := strconv.Atoi(matches[3])
			issue = &Issue{
				Severity: SeverityError,
				Category: CategorySyntax,
				FilePath: matches[1],
				Line:     lineNum,
				Column:   col,
				Message:  matches[4],
			}
		} else if matches := goErrorNoColRegex.FindStringSubmatch(line); len(matches) == 4 {
			// Try format without column
			lineNum, _ := strconv.Atoi(matches[2])
			issue = &Issue{
				Severity: SeverityError,
				Category: CategorySyntax,
				FilePath: matches[1],
				Line:     lineNum,
				Message:  matches[3],
			}
		}

		if issue != nil {
			// Only include issues for the target file (or files in same package)
			if strings.HasSuffix(targetFile, issue.FilePath) ||
				filepath.Base(targetFile) == filepath.Base(issue.FilePath) ||
				filepath.Dir(targetFile) == filepath.Dir(issue.FilePath) {
				issues = append(issues, *issue)
			}
		}
	}

	return issues
}
