package analyzer

import (
	"path/filepath"
	"regexp"
	"strings"
)

// ChangedLines computes which line numbers were added or modified
func ChangedLines(previous, current []byte) map[int]bool {
	changed := make(map[int]bool)

	prevLines := strings.Split(string(previous), "\n")
	currLines := strings.Split(string(current), "\n")

	// Build a set of previous lines for quick lookup
	prevSet := make(map[string]bool)
	for _, line := range prevLines {
		prevSet[line] = true
	}

	// Find lines that are new or changed
	for i, line := range currLines {
		if !prevSet[line] {
			// This line wasn't in previous version - it's new/changed
			changed[i+1] = true // 1-indexed line numbers
			// Also mark surrounding context (2 lines before/after)
			for j := i - 2; j <= i+2; j++ {
				if j >= 0 && j < len(currLines) {
					changed[j+1] = true
				}
			}
		}
	}

	return changed
}

// UserIntent represents what the user is trying to do based on their comments
type UserIntent struct {
	// Recent comments found in the code
	Comments []string
	// TODO items found
	TODOs []string
	// Questions or uncertainties (comments with ?)
	Questions []string
	// The most recent/relevant intent
	Summary string
}

// ExtractIntent parses code to find user comments that indicate intent
// If previousContent is provided, only considers comments near changed lines
func ExtractIntent(content []byte, filePath string) *UserIntent {
	return ExtractIntentFromChange(content, nil, filePath)
}

// ExtractIntentFromChange extracts intent only from changed portions of code
func ExtractIntentFromChange(content, previousContent []byte, filePath string) *UserIntent {
	intent := &UserIntent{
		Comments:  make([]string, 0),
		TODOs:     make([]string, 0),
		Questions: make([]string, 0),
	}

	// If we don't have previous content, we can't know what changed
	// Don't guess - return empty intent
	if len(previousContent) == 0 {
		return intent
	}

	text := string(content)
	ext := filepath.Ext(filePath)
	lines := strings.Split(text, "\n")

	// Compute changed lines
	changedLines := ChangedLines(previousContent, content)

	// If nothing changed, return empty intent
	if len(changedLines) == 0 {
		return intent
	}

	// Extract comments based on language
	var commentsByLine []struct {
		line    int
		comment string
	}

	switch ext {
	case ".go", ".js", ".ts", ".jsx", ".tsx", ".java", ".c", ".cpp", ".rs", ".swift", ".kt", ".sol":
		commentsByLine = extractCStyleCommentsWithLines(lines)
	case ".py", ".rb", ".ex", ".exs":
		commentsByLine = extractHashCommentsWithLines(lines)
	default:
		// Try both styles
		commentsByLine = append(extractCStyleCommentsWithLines(lines), extractHashCommentsWithLines(lines)...)
	}

	// Process comments - only those in changed lines
	for _, c := range commentsByLine {
		// Only consider comments near changes
		if !changedLines[c.line] {
			continue
		}

		comment := strings.TrimSpace(c.comment)
		if comment == "" {
			continue
		}

		// Skip obvious/boilerplate comments
		if isBoilerplateComment(comment) {
			continue
		}

		// Categorize
		lower := strings.ToLower(comment)

		if strings.Contains(lower, "todo") || strings.Contains(lower, "fixme") ||
			strings.Contains(lower, "hack") || strings.Contains(lower, "xxx") {
			intent.TODOs = append(intent.TODOs, comment)
		} else if strings.Contains(comment, "?") {
			intent.Questions = append(intent.Questions, comment)
		} else if isIntentComment(comment) {
			intent.Comments = append(intent.Comments, comment)
		}
	}

	// Build summary - prioritize recent, actionable comments
	intent.Summary = buildIntentSummary(intent)

	return intent
}

// Regex patterns for extracting comments
var (
	// Single-line comments: // comment or # comment
	singleLineCommentC    = regexp.MustCompile(`//\s*(.+)$`)
	singleLineCommentHash = regexp.MustCompile(`#\s*(.+)$`)
	// Multi-line comments: /* comment */
	multiLineComment = regexp.MustCompile(`/\*\s*([\s\S]*?)\s*\*/`)
)

func extractCStyleComments(text string) []string {
	var comments []string
	for _, c := range extractCStyleCommentsWithLines(strings.Split(text, "\n")) {
		comments = append(comments, c.comment)
	}
	return comments
}

func extractHashComments(text string) []string {
	var comments []string
	for _, c := range extractHashCommentsWithLines(strings.Split(text, "\n")) {
		comments = append(comments, c.comment)
	}
	return comments
}

func extractCStyleCommentsWithLines(lines []string) []struct {
	line    int
	comment string
} {
	var comments []struct {
		line    int
		comment string
	}

	// Single-line comments
	for i, line := range lines {
		if matches := singleLineCommentC.FindStringSubmatch(line); len(matches) > 1 {
			comments = append(comments, struct {
				line    int
				comment string
			}{i + 1, matches[1]})
		}
	}

	// Multi-line comments - associate with start line
	text := strings.Join(lines, "\n")
	for _, matches := range multiLineComment.FindAllStringSubmatchIndex(text, -1) {
		if len(matches) >= 4 {
			// Find line number of start of comment
			startPos := matches[0]
			lineNum := strings.Count(text[:startPos], "\n") + 1

			content := text[matches[2]:matches[3]]
			for _, cline := range strings.Split(content, "\n") {
				cline = strings.TrimSpace(cline)
				cline = strings.TrimPrefix(cline, "*")
				cline = strings.TrimSpace(cline)
				if cline != "" {
					comments = append(comments, struct {
						line    int
						comment string
					}{lineNum, cline})
				}
				lineNum++
			}
		}
	}

	return comments
}

func extractHashCommentsWithLines(lines []string) []struct {
	line    int
	comment string
} {
	var comments []struct {
		line    int
		comment string
	}

	for i, line := range lines {
		if matches := singleLineCommentHash.FindStringSubmatch(line); len(matches) > 1 {
			// Skip shebang
			if strings.HasPrefix(matches[1], "!") {
				continue
			}
			comments = append(comments, struct {
				line    int
				comment string
			}{i + 1, matches[1]})
		}
	}

	return comments
}

func isBoilerplateComment(comment string) bool {
	lower := strings.ToLower(comment)
	boilerplate := []string{
		"copyright",
		"license",
		"all rights reserved",
		"generated",
		"auto-generated",
		"do not edit",
		"eslint-disable",
		"nolint",
		"pragma",
		"@ts-",
		"@type",
		"@param",
		"@return",
		"@deprecated",
	}

	for _, b := range boilerplate {
		if strings.Contains(lower, b) {
			return true
		}
	}

	// Very short comments are usually not intent
	if len(comment) < 5 {
		return true
	}

	return false
}

func isIntentComment(comment string) bool {
	lower := strings.ToLower(comment)

	// Comments that indicate intent
	intentIndicators := []string{
		"need to",
		"should",
		"will",
		"going to",
		"want to",
		"trying to",
		"implement",
		"add",
		"fix",
		"change",
		"update",
		"refactor",
		"handle",
		"check",
		"validate",
		"make sure",
		"don't forget",
		"remember to",
		"next:",
		"step:",
		"plan:",
	}

	for _, indicator := range intentIndicators {
		if strings.Contains(lower, indicator) {
			return true
		}
	}

	// Comments that describe what code does (less useful for intent)
	// but still worth capturing if nothing else
	return len(comment) > 20
}

func buildIntentSummary(intent *UserIntent) string {
	// Priority: TODOs > Questions > Recent comments
	if len(intent.TODOs) > 0 {
		// Get most recent TODO (last in file)
		return intent.TODOs[len(intent.TODOs)-1]
	}

	if len(intent.Questions) > 0 {
		return intent.Questions[len(intent.Questions)-1]
	}

	if len(intent.Comments) > 0 {
		// Get most recent intent comment
		return intent.Comments[len(intent.Comments)-1]
	}

	return ""
}

// HasMeaningfulIntent returns true if there's something worth mentioning
func (i *UserIntent) HasMeaningfulIntent() bool {
	return len(i.TODOs) > 0 || len(i.Questions) > 0 || len(i.Comments) > 0
}
