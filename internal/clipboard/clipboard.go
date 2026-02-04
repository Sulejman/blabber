package clipboard

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ContentType represents the type of clipboard content
type ContentType int

const (
	ContentText ContentType = iota
	ContentImage
)

// Watcher monitors clipboard for double-copy, triple-copy events and screenshots
type Watcher struct {
	mu                  sync.Mutex
	lastContent         string
	lastChangeCount     int // macOS pasteboard change count (-1 if unavailable)
	lastCopyTime        time.Time
	copyTimes           []time.Time // Track recent copy times for triple detection
	doubleCopyThreshold time.Duration
	tripleCopyThreshold time.Duration
	pollInterval        time.Duration

	// Pending double-copy (delayed to check for triple)
	pendingDoubleCopy       string
	pendingDoubleCopyTimer  *time.Timer
	doubleCopyGracePeriod   time.Duration // Time to wait for potential 3rd copy

	// Suppression: when true, ignore clipboard changes (e.g. during voice recording
	// where GetSelectedText simulates Cmd+C and pollutes the change count)
	suppressed bool

	// Callbacks
	onDoubleCopy func(content string)
	onTripleCopy func()                 // Called for voice input trigger (triple Cmd+C)
	onImage      func(imagePath string) // Called when image detected on clipboard

	// Debug logging
	debug func(format string, args ...any)
}

// Config holds watcher configuration
type Config struct {
	DoubleCopyThreshold time.Duration // Time window for double-copy detection
	TripleCopyThreshold time.Duration // Time window for triple-copy detection (voice input)
	PollInterval        time.Duration // How often to check clipboard
	Debug               bool
}

// DefaultConfig returns sensible defaults
func DefaultConfig() Config {
	return Config{
		DoubleCopyThreshold: 1500 * time.Millisecond,
		TripleCopyThreshold: 2000 * time.Millisecond, // 3 copies within 2 seconds
		PollInterval:        200 * time.Millisecond,
		Debug:               false,
	}
}

// NewWatcher creates a new clipboard watcher
func NewWatcher(cfg Config, onDoubleCopy func(content string)) *Watcher {
	w := &Watcher{
		doubleCopyThreshold:   cfg.DoubleCopyThreshold,
		tripleCopyThreshold:   cfg.TripleCopyThreshold,
		pollInterval:          cfg.PollInterval,
		doubleCopyGracePeriod: 400 * time.Millisecond, // Wait to see if 3rd copy comes
		onDoubleCopy:          onDoubleCopy,
		copyTimes:             make([]time.Time, 0, 3),
	}

	if cfg.Debug {
		w.debug = func(format string, args ...any) {
			// Will be set by caller
		}
	}

	return w
}

// SetTripleCopyHandler sets the callback for voice input trigger (triple Cmd+C)
func (w *Watcher) SetTripleCopyHandler(handler func()) {
	w.onTripleCopy = handler
}

// SetImageHandler sets the callback for when an image is detected on clipboard
func (w *Watcher) SetImageHandler(handler func(imagePath string)) {
	w.onImage = handler
}

// SetDebugLogger sets the debug logging function
func (w *Watcher) SetDebugLogger(logger func(format string, args ...any)) {
	w.debug = logger
}

// Suppress pauses clipboard detection. Call before actions that
// manipulate the clipboard programmatically (e.g. GetSelectedText).
func (w *Watcher) Suppress() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.suppressed = true
	w.log("[clipboard] Suppressed")
}

// Resume re-enables clipboard detection and resyncs the change count
// so that programmatic clipboard modifications are not treated as user copies.
func (w *Watcher) Resume() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.suppressed = false
	// Resync change count to skip any changes that happened while suppressed
	w.lastChangeCount = getChangeCount()
	w.copyTimes = w.copyTimes[:0]
	w.log("[clipboard] Resumed (resynced change count to %d)", w.lastChangeCount)
}

func (w *Watcher) log(format string, args ...any) {
	if w.debug != nil {
		w.debug(format, args...)
	}
}

// Watch starts monitoring the clipboard. Blocks until context is cancelled.
func (w *Watcher) Watch(ctx context.Context) error {
	ticker := time.NewTicker(w.pollInterval)
	defer ticker.Stop()

	// Initialize with current clipboard state
	w.lastContent = getClipboard()
	w.lastChangeCount = getChangeCount()
	w.lastCopyTime = time.Now()

	w.log("[clipboard] Watcher started, polling every %v", w.pollInterval)
	w.log("[clipboard] Double-copy threshold: %v, Triple-copy threshold: %v", w.doubleCopyThreshold, w.tripleCopyThreshold)
	w.log("[clipboard] Using change count detection: %v", w.lastChangeCount >= 0)

	for {
		select {
		case <-ctx.Done():
			w.log("[clipboard] Watcher stopped")
			return nil
		case <-ticker.C:
			w.checkClipboard()
		}
	}
}

func (w *Watcher) checkClipboard() {
	changeCount := getChangeCount()

	w.mu.Lock()
	defer w.mu.Unlock()

	// Skip while suppressed (e.g. during voice recording)
	if w.suppressed {
		return
	}

	// Detect if a copy happened via change count
	if changeCount < 0 || w.lastChangeCount < 0 || changeCount == w.lastChangeCount {
		return
	}

	w.log("[clipboard] Copy detected via change count (%d -> %d)", w.lastChangeCount, changeCount)

	now := time.Now()

	// Track copy times for triple-copy detection
	w.copyTimes = append(w.copyTimes, now)
	// Keep only copies within the threshold window
	cutoff := now.Add(-w.tripleCopyThreshold)
	validTimes := make([]time.Time, 0, len(w.copyTimes))
	for _, t := range w.copyTimes {
		if t.After(cutoff) {
			validTimes = append(validTimes, t)
		}
	}
	w.copyTimes = validTimes

	// Check for triple-copy (3 copies within threshold = voice input trigger)
	if len(w.copyTimes) >= 3 && w.onTripleCopy != nil {
		w.log("[clipboard] Triple-copy detected! Starting voice input...")
		// Cancel any pending double-copy
		if w.pendingDoubleCopyTimer != nil {
			w.pendingDoubleCopyTimer.Stop()
			w.pendingDoubleCopyTimer = nil
			w.pendingDoubleCopy = ""
			w.log("[clipboard] Cancelled pending double-copy")
		}
		w.copyTimes = w.copyTimes[:0] // Reset
		w.lastChangeCount = changeCount
		w.lastCopyTime = now
		go w.onTripleCopy()
		return
	}

	timeSinceLastCopy := now.Sub(w.lastCopyTime)

	// Check what type of content is on clipboard
	contentType := getClipboardType()
	w.log("[clipboard] Content type: %v", contentType)

	if contentType == ContentImage {
		// Image detected - save and notify
		w.log("[clipboard] Image detected on clipboard")
		if w.onImage != nil {
			imagePath, err := saveClipboardImage()
			if err != nil {
				w.log("[clipboard] Failed to save image: %v", err)
			} else {
				w.log("[clipboard] Saved image to: %s", imagePath)
				go w.onImage(imagePath)
			}
		}
	} else if contentType == ContentText {
		// Text content - check for double-copy
		content := getClipboard()
		if content == "" {
			w.lastChangeCount = changeCount
			w.lastCopyTime = now
			return
		}

		// Check for double-copy (two copies within threshold)
		// Use a grace period to wait for potential 3rd copy
		if len(w.copyTimes) == 2 && timeSinceLastCopy <= w.doubleCopyThreshold {
			w.log("[clipboard] Potential double-copy detected, waiting for possible 3rd... (interval: %v)", timeSinceLastCopy)

			// Truncate if too long
			truncated := content
			if len(truncated) > 4000 {
				truncated = truncated[:4000] + "\n...[truncated]"
			}

			// Cancel any existing timer
			if w.pendingDoubleCopyTimer != nil {
				w.pendingDoubleCopyTimer.Stop()
			}

			// Store content and start grace period timer
			w.pendingDoubleCopy = truncated
			w.pendingDoubleCopyTimer = time.AfterFunc(w.doubleCopyGracePeriod, func() {
				w.mu.Lock()
				content := w.pendingDoubleCopy
				w.pendingDoubleCopy = ""
				w.pendingDoubleCopyTimer = nil
				w.mu.Unlock()

				if content != "" && w.onDoubleCopy != nil {
					w.log("[clipboard] Grace period elapsed, firing double-copy")
					w.onDoubleCopy(content)
				}
			})
		}

		w.lastContent = content
	}

	w.lastChangeCount = changeCount
	w.lastCopyTime = now
}

// getClipboardType checks what type of content is on the clipboard
func getClipboardType() ContentType {
	// Check if clipboard has image data using osascript
	script := `use framework "AppKit"
set pb to current application's NSPasteboard's generalPasteboard()
set types to pb's types() as list
if types contains "public.png" or types contains "public.tiff" or types contains "public.jpeg" then
	return "image"
else
	return "text"
end if`

	cmd := exec.Command("osascript", "-e", script)
	out, err := cmd.Output()
	if err == nil {
		result := strings.TrimSpace(string(out))
		if result == "image" {
			return ContentImage
		}
	}
	return ContentText
}

// saveClipboardImage saves the clipboard image to a temp file and returns the path
func saveClipboardImage() (string, error) {
	// Create temp file
	tmpDir := os.TempDir()
	imagePath := filepath.Join(tmpDir, "blabber-screenshot.png")

	// Save clipboard image using osascript
	script := `use framework "AppKit"
use framework "Foundation"
use scripting additions

set pb to current application's NSPasteboard's generalPasteboard()
set imgData to pb's dataForType:"public.png"

if imgData is missing value then
	-- Try TIFF format
	set imgData to pb's dataForType:"public.tiff"
	if imgData is not missing value then
		set img to current application's NSImage's alloc()'s initWithData:imgData
		set tiffRep to img's TIFFRepresentation()
		set bitmapRep to current application's NSBitmapImageRep's imageRepWithData:tiffRep
		set imgData to bitmapRep's representationUsingType:(current application's NSPNGFileType) |properties|:(missing value)
	end if
end if

if imgData is not missing value then
	imgData's writeToFile:"` + imagePath + `" atomically:true
	return "ok"
else
	return "no image"
end if`

	cmd := exec.Command("osascript", "-e", script)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}

	result := strings.TrimSpace(string(out))
	if result != "ok" {
		return "", os.ErrNotExist
	}

	return imagePath, nil
}

// getClipboard reads the system clipboard text
func getClipboard() string {
	cmd := exec.Command("pbpaste")
	out, err := cmd.Output()
	if err == nil && len(out) > 0 {
		return strings.TrimSpace(string(out))
	}
	return ""
}

// getChangeCount returns the pasteboard change count (macOS only)
// Returns -1 if not available
func getChangeCount() int {
	cmd := exec.Command("osascript", "-e",
		`use framework "AppKit"
		return (current application's NSPasteboard's generalPasteboard's changeCount) as integer`)
	out, err := cmd.Output()
	if err == nil {
		countStr := strings.TrimSpace(string(out))
		count := 0
		for _, c := range countStr {
			if c >= '0' && c <= '9' {
				count = count*10 + int(c-'0')
			}
		}
		if count > 0 || countStr == "0" {
			return count
		}
	}
	return -1
}

// GetClipboard is a public helper to read clipboard once
func GetClipboard() string {
	return getClipboard()
}

// GetSelectedText captures currently selected text by simulating Cmd+C
// Returns the selected text, or empty string if nothing selected
// Note: This temporarily modifies the clipboard but restores it afterwards
func GetSelectedText() string {
	// Save current clipboard
	oldClipboard := getClipboard()
	oldChangeCount := getChangeCount()

	// Clear clipboard first to detect if copy actually happened
	clearClipboard()

	// Simulate Cmd+C using osascript
	script := `tell application "System Events" to keystroke "c" using command down`
	cmd := exec.Command("osascript", "-e", script)
	cmd.Run()

	// Wait a bit for the copy to complete
	time.Sleep(100 * time.Millisecond)

	// Check if clipboard changed
	newChangeCount := getChangeCount()
	selectedText := ""

	if newChangeCount != oldChangeCount {
		selectedText = getClipboard()
	}

	// Restore original clipboard if we had content
	if oldClipboard != "" {
		setClipboard(oldClipboard)
	}

	return selectedText
}

// clearClipboard clears the system clipboard
func clearClipboard() {
	cmd := exec.Command("osascript", "-e", `set the clipboard to ""`)
	cmd.Run()
}

// setClipboard sets the system clipboard content
func setClipboard(content string) {
	cmd := exec.Command("pbcopy")
	cmd.Stdin = strings.NewReader(content)
	cmd.Run()
}
