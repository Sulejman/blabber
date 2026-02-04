package tui

import "time"

// LogCategory distinguishes log entry types for coloring.
type LogCategory int

const (
	LogSystem  LogCategory = iota // grey — internal status messages
	LogAction                     // cyan — user-triggered actions (double-copy, screenshot, voice)
	LogUser                       // green — what the user said / copied
	LogBlabber                    // yellow — blabber's spoken responses
	LogError                      // red — errors
)

// stateMsg updates the wave state and optional status message.
type stateMsg struct {
	state   State
	message string
}

// logMsg appends a line to the scrollable log area.
type logMsg struct {
	text     string
	category LogCategory
}

// audioLevelMsg updates the VU meter level (0.0–1.0).
type audioLevelMsg struct {
	level float32
}

// fileMsg shows the last-modified filename in the header.
type fileMsg struct {
	name string
}

// componentInfoMsg populates the header with component details.
type componentInfoMsg struct {
	ttsName  string
	llmName  string
	mode     string
	watchDir string
}

// tickMsg drives the animation loop.
type tickMsg time.Time
