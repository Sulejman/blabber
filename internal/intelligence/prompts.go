package intelligence

import (
	"bytes"
	"strings"
	"text/template"
)

// Prompt template names
const (
	PromptFileChange       = "file_change"
	PromptVoiceQuestion    = "voice_question"
	PromptClipboardAnalysis = "clipboard_analysis"
	PromptImageAnalysis    = "image_analysis"
)

// PromptContext holds the variables available to prompt templates
type PromptContext struct {
	ProjectContext string
	Goals          string
	History        string
	FilePath       string
	ErrorLines     string
	UserIntent     string
	Questions      string
	TODOs          string
	Comments       string
	ClipboardText  string
	VoiceQuestion  string
	ImagePath      string
	CallGraph      string
}

var promptTemplates = map[string]string{
	PromptFileChange: `{{if .ProjectContext}}{{.ProjectContext}}
{{end}}File: {{.FilePath}}

{{if .ErrorLines}}Linter errors:
{{.ErrorLines}}

{{end}}{{if .Questions}}User is asking:
{{.Questions}}

{{end}}{{if .TODOs}}TODOs found:
{{.TODOs}}

{{end}}{{if .Comments}}User comment:
{{.Comments}}

{{end}}{{if and .ErrorLines .UserIntent}}Address the errors and answer the user's question. Use tools to explore the codebase if needed. Be concise but helpful.{{else if .ErrorLines}}Summarize these errors and suggest how to fix them. Be concise but helpful.{{else if .UserIntent}}Answer the user's question or address their comment. Use Read, Grep, Glob tools to explore the codebase and find the relevant code. Be concise but helpful.{{end}}`,

	PromptVoiceQuestion: `{{if .History}}{{.History}}{{end}}{{if .ProjectContext}}{{.ProjectContext}}
{{end}}{{if .ClipboardText}}Selected text for context:
` + "```" + `
{{.ClipboardText}}
` + "```" + `

{{end}}User asked via voice: {{.VoiceQuestion}}

Provide a helpful, concise spoken response. Consider the project context, goals, conversation history, and the selected text when answering.`,

	PromptClipboardAnalysis: `{{if .ProjectContext}}{{.ProjectContext}}
{{end}}{{if .CallGraph}}{{.CallGraph}}
Explain what this function does based on the call trace above. Be concise but thorough.{{else}}User copied (double-copy to analyze):
` + "```" + `
{{.ClipboardText}}
` + "```" + `

IMPORTANT: Focus ONLY on explaining the copied text above. Ignore any build errors or diagnostics in the project. If it's an error or log, explain the cause. If it's code, explain what it does. Be concise.{{end}}`,

	PromptImageAnalysis: `{{if .ProjectContext}}{{.ProjectContext}}
{{end}}Read and analyze this screenshot: {{.ImagePath}}

Describe what you see. If it's code, explain it. If it's an error, explain the cause and fix. If it's a UI, describe what's shown. Be concise but helpful.`,
}

// RenderPrompt renders a prompt template with the given context
func RenderPrompt(name string, ctx PromptContext) (string, error) {
	tmplStr, ok := promptTemplates[name]
	if !ok {
		return "", nil
	}

	tmpl, err := template.New(name).Parse(tmplStr)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, ctx); err != nil {
		return "", err
	}

	return strings.TrimSpace(buf.String()), nil
}
