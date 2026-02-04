package linter

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// PythonLinter uses ruff or flake8 for linting
type PythonLinter struct {
	hasRuff   bool
	hasFlake8 bool
	hasMypy   bool
}

// NewPythonLinter creates a new Python linter
func NewPythonLinter() *PythonLinter {
	return &PythonLinter{}
}

func (l *PythonLinter) Name() string {
	return "python"
}

func (l *PythonLinter) Supports(filePath string) bool {
	return filepath.Ext(filePath) == ".py"
}

func (l *PythonLinter) Available() bool {
	// Check for ruff (preferred - fast)
	_, err := exec.LookPath("ruff")
	l.hasRuff = err == nil

	// Check for flake8 as fallback
	_, err = exec.LookPath("flake8")
	l.hasFlake8 = err == nil

	// Check for mypy (type checking)
	_, err = exec.LookPath("mypy")
	l.hasMypy = err == nil

	return l.hasRuff || l.hasFlake8 || l.hasMypy
}

func (l *PythonLinter) Analyze(ctx context.Context, filePath string, content []byte) ([]Issue, error) {
	var issues []Issue

	// Prefer ruff (much faster)
	if l.hasRuff {
		ruffIssues := l.runRuff(ctx, filePath)
		issues = append(issues, ruffIssues...)
	} else if l.hasFlake8 {
		flake8Issues := l.runFlake8(ctx, filePath)
		issues = append(issues, flake8Issues...)
	}

	// Run mypy for type checking if available
	if l.hasMypy {
		mypyIssues := l.runMypy(ctx, filePath)
		issues = append(issues, mypyIssues...)
	}

	return issues, nil
}

func (l *PythonLinter) runRuff(ctx context.Context, filePath string) []Issue {
	cmd := exec.CommandContext(ctx, "ruff", "check", "--output-format=json", filePath)

	output, _ := cmd.Output()

	var ruffOutput []struct {
		Code     string `json:"code"`
		Message  string `json:"message"`
		Location struct {
			Row    int `json:"row"`
			Column int `json:"column"`
		} `json:"location"`
		Filename string `json:"filename"`
	}

	if err := json.Unmarshal(output, &ruffOutput); err != nil {
		return nil
	}

	var issues []Issue
	for _, ri := range ruffOutput {
		severity := SeverityWarning
		category := CategoryStyle

		// Classify based on code prefix
		if strings.HasPrefix(ri.Code, "E") || strings.HasPrefix(ri.Code, "F") {
			severity = SeverityError
			category = CategorySyntax
		}

		issues = append(issues, Issue{
			Severity: severity,
			Category: category,
			FilePath: ri.Filename,
			Line:     ri.Location.Row,
			Column:   ri.Location.Column,
			Message:  ri.Message,
			RuleID:   ri.Code,
		})
	}

	return issues
}

func (l *PythonLinter) runFlake8(ctx context.Context, filePath string) []Issue {
	cmd := exec.CommandContext(ctx, "flake8", "--format=%(path)s:%(row)d:%(col)d: %(code)s %(text)s", filePath)

	output, _ := cmd.CombinedOutput()

	var issues []Issue
	// Parse flake8 output: file:line:col: CODE message
	flake8Regex := regexp.MustCompile(`^(.+?):(\d+):(\d+):\s*(\w+)\s+(.+)$`)

	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		matches := flake8Regex.FindStringSubmatch(line)
		if len(matches) != 6 {
			continue
		}

		lineNum, _ := strconv.Atoi(matches[2])
		col, _ := strconv.Atoi(matches[3])

		severity := SeverityWarning
		if strings.HasPrefix(matches[4], "E") || strings.HasPrefix(matches[4], "F") {
			severity = SeverityError
		}

		issues = append(issues, Issue{
			Severity: severity,
			Category: CategoryStyle,
			FilePath: matches[1],
			Line:     lineNum,
			Column:   col,
			Message:  matches[5],
			RuleID:   matches[4],
		})
	}

	return issues
}

func (l *PythonLinter) runMypy(ctx context.Context, filePath string) []Issue {
	cmd := exec.CommandContext(ctx, "mypy", "--no-error-summary", "--show-column-numbers", filePath)

	output, _ := cmd.CombinedOutput()

	var issues []Issue
	// Parse mypy output: file:line:col: severity: message
	mypyRegex := regexp.MustCompile(`^(.+?):(\d+):(\d+):\s*(error|warning|note):\s*(.+)$`)

	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		matches := mypyRegex.FindStringSubmatch(line)
		if len(matches) != 6 {
			continue
		}

		lineNum, _ := strconv.Atoi(matches[2])
		col, _ := strconv.Atoi(matches[3])

		severity := SeverityWarning
		switch matches[4] {
		case "error":
			severity = SeverityError
		case "note":
			severity = SeverityInfo
		}

		issues = append(issues, Issue{
			Severity: severity,
			Category: CategoryType,
			FilePath: matches[1],
			Line:     lineNum,
			Column:   col,
			Message:  matches[5],
			RuleID:   "mypy",
		})
	}

	return issues
}
