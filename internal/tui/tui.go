package tui

// State represents the current daemon state
type State int

const (
	StateIdle State = iota
	StateWatching
	StateDetected
	StateAnalyzing
	StateThinking
	StateSpeaking
	StateError
)
