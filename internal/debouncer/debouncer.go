package debouncer

import (
	"encoding/json"
	"os"
	"sync"
	"time"
)

// Debouncer prevents rapid-fire voice messages
type Debouncer struct {
	interval  time.Duration
	lastSpoke map[string]time.Time
	mu        sync.Mutex
	statePath string
}

// State is persisted to disk to survive process restarts
type State struct {
	LastSpoke map[string]int64 `json:"last_spoke"` // Unix timestamp
}

// New creates a new Debouncer
func New(intervalMs int, statePath string) *Debouncer {
	d := &Debouncer{
		interval:  time.Duration(intervalMs) * time.Millisecond,
		lastSpoke: make(map[string]time.Time),
		statePath: statePath,
	}

	// Load existing state
	d.loadState()

	return d
}

// ShouldSpeak returns true if enough time has passed since the last message
func (d *Debouncer) ShouldSpeak(key string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := time.Now()
	last, exists := d.lastSpoke[key]

	if !exists || now.Sub(last) > d.interval {
		d.lastSpoke[key] = now
		d.saveState()
		return true
	}

	return false
}

// Reset clears all debounce state
func (d *Debouncer) Reset() {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.lastSpoke = make(map[string]time.Time)
	d.saveState()
}

func (d *Debouncer) loadState() {
	if d.statePath == "" {
		return
	}

	data, err := os.ReadFile(d.statePath)
	if err != nil {
		return // File doesn't exist yet, that's fine
	}

	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return
	}

	// Convert Unix timestamps back to time.Time
	for k, v := range state.LastSpoke {
		d.lastSpoke[k] = time.Unix(v, 0)
	}

	// Clean up old entries (older than 1 hour)
	cutoff := time.Now().Add(-1 * time.Hour)
	for k, v := range d.lastSpoke {
		if v.Before(cutoff) {
			delete(d.lastSpoke, k)
		}
	}
}

func (d *Debouncer) saveState() {
	if d.statePath == "" {
		return
	}

	state := State{
		LastSpoke: make(map[string]int64),
	}

	for k, v := range d.lastSpoke {
		state.LastSpoke[k] = v.Unix()
	}

	data, err := json.Marshal(state)
	if err != nil {
		return
	}

	os.WriteFile(d.statePath, data, 0644)
}
