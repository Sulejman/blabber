package llm

import (
	"fmt"
	"path/filepath"
	"strings"
)

// CodeContext holds information about the code being analyzed
type CodeContext struct {
	FilePath   string
	Content    []byte
	Issues     []IssueInfo
	UserIntent string   // From comments - what the user is trying to do
	TODOs      []string // TODO comments found
	Questions  []string // Questions in comments
}

// BuildPrompt constructs the LLM prompt based on context
func BuildPrompt(req AnalysisRequest) string {
	filename := filepath.Base(req.FilePath)
	lang := detectLanguage(req.FilePath)

	// If there are errors, focus on those
	if len(req.Issues) > 0 {
		return buildErrorPrompt(filename, req.Issues)
	}

	// No errors - check if user has expressed intent via comments
	if req.Language != "" && strings.Contains(req.Language, "intent:") {
		return buildIntentAwarePrompt(filename, lang, req.Content, req.Language)
	}

	// No errors, no clear intent - be very selective about feedback
	return buildMinimalPrompt(filename, lang, req.Content)
}

func buildErrorPrompt(filename string, issues []IssueInfo) string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("Developer saved %s and got:\n", filename))

	for i, issue := range issues {
		if i >= 3 {
			sb.WriteString(fmt.Sprintf("...plus %d more issues\n", len(issues)-3))
			break
		}
		if issue.Line > 0 {
			sb.WriteString(fmt.Sprintf("- Line %d: %s\n", issue.Line, issue.Message))
		} else {
			sb.WriteString(fmt.Sprintf("- %s\n", issue.Message))
		}
	}

	sb.WriteString(`
Respond with ONE brief sentence explaining the main problem.
- Be specific about what's wrong
- Sound natural when spoken
- Skip if the error message is already clear enough

If the error is self-explanatory, respond with just: SKIP`)

	return sb.String()
}

func buildIntentAwarePrompt(filename, lang string, content []byte, intentInfo string) string {
	var sb strings.Builder

	// Parse intent info (format: "intent: <summary> | todos: <count> | questions: <count>")
	sb.WriteString(fmt.Sprintf("Developer is working on %s (%s).\n\n", filename, lang))

	// Extract intent from the info string
	if strings.Contains(intentInfo, "intent:") {
		parts := strings.SplitN(intentInfo, "intent:", 2)
		if len(parts) > 1 {
			intent := strings.TrimSpace(strings.Split(parts[1], "|")[0])
			sb.WriteString(fmt.Sprintf("Their comment says: \"%s\"\n\n", intent))
		}
	}

	// Show relevant code snippet
	code := string(content)
	if len(code) > 1000 {
		code = code[len(code)-800:] // Focus on recent code (end of file)
	}
	sb.WriteString(fmt.Sprintf("Recent code:\n```%s\n%s\n```\n\n", lang, code))

	sb.WriteString(`Based on their comment about what they're trying to do:
- If they seem stuck or the code doesn't match their intent, offer a brief helpful suggestion
- If they're on track, say nothing (respond: SKIP)
- If there's an obvious improvement related to their goal, mention it briefly

Respond with ONE sentence or SKIP. Be genuinely helpful, not generic.`)

	return sb.String()
}

func buildMinimalPrompt(filename, lang string, content []byte) string {
	var sb strings.Builder

	code := string(content)
	if len(code) > 800 {
		code = code[len(code)-600:]
	}

	sb.WriteString(fmt.Sprintf("Developer saved %s:\n```%s\n%s\n```\n\n", filename, lang, code))

	sb.WriteString(`Only respond if you notice something important:
- A likely bug or logic error
- A security concern
- An obvious mistake

For normal code changes, respond: SKIP

If there IS something worth mentioning, keep it to ONE brief sentence.
Don't comment on style, don't give generic praise, don't state the obvious.`)

	return sb.String()
}

// BuildContextPrompt creates a prompt with full code context
func BuildContextPrompt(ctx CodeContext) string {
	var sb strings.Builder

	filename := filepath.Base(ctx.FilePath)
	lang := detectLanguage(ctx.FilePath)

	// Start with what we know about user's intent
	if ctx.UserIntent != "" {
		sb.WriteString(fmt.Sprintf("Developer is working on %s.\n", filename))
		sb.WriteString(fmt.Sprintf("Their goal (from comments): \"%s\"\n\n", ctx.UserIntent))
	}

	// Add TODOs if present
	if len(ctx.TODOs) > 0 {
		sb.WriteString("TODOs they've noted:\n")
		for i, todo := range ctx.TODOs {
			if i >= 3 {
				break
			}
			sb.WriteString(fmt.Sprintf("- %s\n", todo))
		}
		sb.WriteString("\n")
	}

	// Add questions if present
	if len(ctx.Questions) > 0 {
		sb.WriteString("Questions in their comments:\n")
		for i, q := range ctx.Questions {
			if i >= 2 {
				break
			}
			sb.WriteString(fmt.Sprintf("- %s\n", q))
		}
		sb.WriteString("\n")
	}

	// Add issues if present
	if len(ctx.Issues) > 0 {
		sb.WriteString("Current issues:\n")
		for i, issue := range ctx.Issues {
			if i >= 3 {
				break
			}
			sb.WriteString(fmt.Sprintf("- Line %d: %s\n", issue.Line, issue.Message))
		}
		sb.WriteString("\n")
	}

	// Add recent code
	code := string(ctx.Content)
	if len(code) > 1200 {
		code = code[len(code)-1000:]
	}
	sb.WriteString(fmt.Sprintf("Recent code:\n```%s\n%s\n```\n\n", lang, code))

	// Instructions based on context
	if len(ctx.Issues) > 0 {
		sb.WriteString("Help with the errors. One sentence, specific to their code.")
	} else if ctx.UserIntent != "" {
		sb.WriteString(`Based on their stated goal:
- Offer a specific, helpful suggestion if relevant
- Or respond SKIP if they're doing fine
One sentence max.`)
	} else {
		sb.WriteString(`Only speak if you notice:
- A bug or likely error
- Security issue
- Clear mistake
Otherwise: SKIP`)
	}

	return sb.String()
}

func detectLanguage(filePath string) string {
	ext := filepath.Ext(filePath)
	switch ext {
	case ".go":
		return "go"
	case ".ts", ".tsx":
		return "typescript"
	case ".js", ".jsx":
		return "javascript"
	case ".py":
		return "python"
	case ".ex", ".exs":
		return "elixir"
	case ".rs":
		return "rust"
	case ".rb":
		return "ruby"
	case ".java":
		return "java"
	case ".kt":
		return "kotlin"
	case ".swift":
		return "swift"
	case ".c":
		return "c"
	case ".cpp", ".cc", ".cxx":
		return "cpp"
	default:
		return "code"
	}
}
