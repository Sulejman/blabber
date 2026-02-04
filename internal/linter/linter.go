package linter

import (
	"context"
	"fmt"
	"time"
)

// Severity indicates how important an issue is
type Severity int

const (
	SeverityHint Severity = iota
	SeverityInfo
	SeverityWarning
	SeverityError
)

func (s Severity) String() string {
	return []string{"Hint", "Info", "Warning", "Error"}[s]
}

// Category classifies the type of issue
type Category int

const (
	CategorySyntax Category = iota
	CategoryType
	CategoryLogic
	CategoryStyle
	CategorySecurity
	CategoryPerformance
)

func (c Category) String() string {
	return []string{"Syntax", "Type", "Logic", "Style", "Security", "Performance"}[c]
}

// Issue represents a code problem found by analysis
type Issue struct {
	Severity   Severity
	Category   Category
	Message    string
	FilePath   string
	Line       int
	Column     int
	Suggestion string // Optional improvement suggestion
	RuleID     string // e.g., "go-vet-printf", "eslint-no-unused-vars"
}

func (i Issue) String() string {
	if i.Line > 0 {
		return fmt.Sprintf("%s:%d: %s: %s", i.FilePath, i.Line, i.Severity, i.Message)
	}
	return fmt.Sprintf("%s: %s: %s", i.FilePath, i.Severity, i.Message)
}

// Linter analyzes code and reports issues
type Linter interface {
	// Name returns the linter name for logging
	Name() string

	// Supports returns true if this linter can analyze the given file
	Supports(filePath string) bool

	// Analyze runs analysis and returns issues
	Analyze(ctx context.Context, filePath string, content []byte) ([]Issue, error)

	// Available returns true if the linter tool is installed
	Available() bool
}

// Result contains the analysis outcome for a single linter
type Result struct {
	FilePath   string
	Issues     []Issue
	Duration   time.Duration
	LinterName string
	Error      error
}

// HasErrors returns true if any issues are errors
func (r *Result) HasErrors() bool {
	for _, issue := range r.Issues {
		if issue.Severity == SeverityError {
			return true
		}
	}
	return false
}

// HasWarnings returns true if any issues are warnings
func (r *Result) HasWarnings() bool {
	for _, issue := range r.Issues {
		if issue.Severity == SeverityWarning {
			return true
		}
	}
	return false
}

// ErrorCount returns the number of errors
func (r *Result) ErrorCount() int {
	count := 0
	for _, issue := range r.Issues {
		if issue.Severity == SeverityError {
			count++
		}
	}
	return count
}

// WarningCount returns the number of warnings
func (r *Result) WarningCount() int {
	count := 0
	for _, issue := range r.Issues {
		if issue.Severity == SeverityWarning {
			count++
		}
	}
	return count
}

// Summary returns a brief summary of the result
func (r *Result) Summary() string {
	if len(r.Issues) == 0 {
		return ""
	}

	errors := r.ErrorCount()
	warnings := r.WarningCount()

	if errors > 0 && warnings > 0 {
		return fmt.Sprintf("%d errors, %d warnings", errors, warnings)
	}
	if errors > 0 {
		if errors == 1 {
			return "1 error"
		}
		return fmt.Sprintf("%d errors", errors)
	}
	if warnings > 0 {
		if warnings == 1 {
			return "1 warning"
		}
		return fmt.Sprintf("%d warnings", warnings)
	}
	return fmt.Sprintf("%d issues", len(r.Issues))
}
