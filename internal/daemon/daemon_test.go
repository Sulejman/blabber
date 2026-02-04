package daemon

import (
	"testing"
)

func TestExtractFunctionName(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "simple function name",
			input:    "handleEvent",
			expected: "handleEvent",
		},
		{
			name:     "function with parens",
			input:    "handleEvent()",
			expected: "handleEvent",
		},
		{
			name:     "func keyword prefix",
			input:    "func handleEvent(ctx context.Context)",
			expected: "handleEvent",
		},
		{
			name:     "go method with receiver",
			input:    "func (d *Daemon) handleEvent(ctx context.Context) error {",
			expected: "handleEvent",
		},
		{
			name:     "empty string",
			input:    "",
			expected: "",
		},
		{
			name:     "multiline with func",
			input:    "// some comment\nfunc processEvents(ctx context.Context) {\n\t// body\n}",
			expected: "processEvents",
		},
		{
			name:     "not a function",
			input:    "this is just a sentence about code",
			expected: "",
		},
		{
			name:     "number-only string",
			input:    "12345",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := extractFunctionName(tt.input)
			if result != tt.expected {
				t.Errorf("extractFunctionName(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestIsValidIdentifier(t *testing.T) {
	tests := []struct {
		input    string
		expected bool
	}{
		{"foo", true},
		{"Foo", true},
		{"_foo", true},
		{"foo123", true},
		{"foo_bar", true},
		{"", false},
		{"123foo", false},
		{"foo-bar", false},
		{"foo bar", false},
		{"foo.bar", false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := isValidIdentifier(tt.input)
			if result != tt.expected {
				t.Errorf("isValidIdentifier(%q) = %v, want %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestTruncateString(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		maxLen   int
		expected string
	}{
		{
			name:     "short string",
			input:    "hello",
			maxLen:   10,
			expected: "hello",
		},
		{
			name:     "exact length",
			input:    "hello",
			maxLen:   5,
			expected: "hello",
		},
		{
			name:     "truncated",
			input:    "hello world",
			maxLen:   5,
			expected: "hello...",
		},
		{
			name:     "newlines replaced",
			input:    "hello\nworld",
			maxLen:   20,
			expected: "hello\\nworld",
		},
		{
			name:     "newlines replaced and truncated",
			input:    "hello\nworld\nfoo",
			maxLen:   10,
			expected: "hello\\nwor...",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := truncateString(tt.input, tt.maxLen)
			if result != tt.expected {
				t.Errorf("truncateString(%q, %d) = %q, want %q", tt.input, tt.maxLen, result, tt.expected)
			}
		})
	}
}
