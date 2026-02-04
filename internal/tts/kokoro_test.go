package tts

import (
	"testing"
)

func TestSplitSentences(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected []string
	}{
		{
			name:     "single sentence",
			input:    "Hello world",
			expected: []string{"Hello world"},
		},
		{
			name:     "two sentences",
			input:    "Hello world. How are you?",
			expected: []string{"Hello world", "How are you"},
		},
		{
			name:     "exclamation and question",
			input:    "Watch out! What happened?",
			expected: []string{"Watch out", "What happened"},
		},
		{
			name:     "empty string",
			input:    "",
			expected: nil,
		},
		{
			name:     "whitespace only",
			input:    "   ",
			expected: nil, // all whitespace, nothing to speak
		},
		{
			name:     "multiple periods",
			input:    "First sentence... Second sentence.",
			expected: []string{"First sentence", "Second sentence"},
		},
		{
			name:     "single word",
			input:    "Hello",
			expected: []string{"Hello"},
		},
		{
			name:     "trailing whitespace",
			input:    "  Hello world.  Goodbye.  ",
			expected: []string{"Hello world", "Goodbye"},
		},
		{
			name:     "abbreviation Dr.",
			input:    "Dr. Smith said hello. Then left.",
			expected: []string{"Dr. Smith said hello", "Then left"},
		},
		{
			name:     "abbreviation e.g.",
			input:    "e.g. this works. And this.",
			expected: []string{"e.g. this works", "And this"},
		},
		{
			name:     "abbreviation vs.",
			input:    "React vs. Vue is debated. Both are good.",
			expected: []string{"React vs. Vue is debated", "Both are good"},
		},
		{
			name:     "ellipsis splits",
			input:    "Wait... really? Yes.",
			expected: []string{"Wait", "really", "Yes"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := splitSentences(tt.input)
			if len(result) != len(tt.expected) {
				t.Errorf("splitSentences(%q) = %v (len %d), want %v (len %d)",
					tt.input, result, len(result), tt.expected, len(tt.expected))
				return
			}
			for i := range result {
				if result[i] != tt.expected[i] {
					t.Errorf("splitSentences(%q)[%d] = %q, want %q",
						tt.input, i, result[i], tt.expected[i])
				}
			}
		})
	}
}
