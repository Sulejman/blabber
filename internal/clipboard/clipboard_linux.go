//go:build linux

package clipboard

import (
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// Linux clipboard uses xclip/xsel (X11) or wl-copy/wl-paste (Wayland).
// Wayland is preferred when $WAYLAND_DISPLAY is set.

var (
	clipOnce    sync.Once
	useWayland  bool
	hasXclip    bool
	hasXsel     bool
	hasXdotool  bool
	hasWlCopy   bool
	hasWlPaste  bool
)

func detectTools() {
	clipOnce.Do(func() {
		useWayland = os.Getenv("WAYLAND_DISPLAY") != ""
		_, hasWlCopyErr := exec.LookPath("wl-copy")
		hasWlCopy = hasWlCopyErr == nil
		_, hasWlPasteErr := exec.LookPath("wl-paste")
		hasWlPaste = hasWlPasteErr == nil
		_, hasXclipErr := exec.LookPath("xclip")
		hasXclip = hasXclipErr == nil
		_, hasXselErr := exec.LookPath("xsel")
		hasXsel = hasXselErr == nil
		_, hasXdotoolErr := exec.LookPath("xdotool")
		hasXdotool = hasXdotoolErr == nil
	})
}

// getClipboard reads the system clipboard text
func getClipboard() string {
	detectTools()

	var cmd *exec.Cmd
	if useWayland && hasWlPaste {
		cmd = exec.Command("wl-paste", "--no-newline")
	} else if hasXclip {
		cmd = exec.Command("xclip", "-selection", "clipboard", "-o")
	} else if hasXsel {
		cmd = exec.Command("xsel", "--clipboard", "--output")
	} else {
		return ""
	}

	out, err := cmd.Output()
	if err == nil && len(out) > 0 {
		return strings.TrimSpace(string(out))
	}
	return ""
}

// setClipboard sets the system clipboard content
func setClipboard(content string) {
	detectTools()

	var cmd *exec.Cmd
	if useWayland && hasWlCopy {
		cmd = exec.Command("wl-copy")
	} else if hasXclip {
		cmd = exec.Command("xclip", "-selection", "clipboard")
	} else if hasXsel {
		cmd = exec.Command("xsel", "--clipboard", "--input")
	} else {
		return
	}

	cmd.Stdin = strings.NewReader(content)
	cmd.Run()
}

// clearClipboard clears the system clipboard
func clearClipboard() {
	setClipboard("")
}

// changeCounter emulates macOS NSPasteboard changeCount using content hashing.
// Each time the clipboard content hash changes, the counter increments.
var (
	changeMu      sync.Mutex
	changeCounter int = 0
	lastHash      [sha256.Size]byte
	changeInited  bool
)

// getChangeCount returns a monotonically increasing counter that increments
// when clipboard content changes. This emulates macOS NSPasteboard.changeCount.
func getChangeCount() int {
	detectTools()

	// If no clipboard tool is available, return -1
	if !(useWayland && hasWlPaste) && !hasXclip && !hasXsel {
		return -1
	}

	content := getClipboard()
	hash := sha256.Sum256([]byte(content))

	changeMu.Lock()
	defer changeMu.Unlock()

	if !changeInited {
		lastHash = hash
		changeInited = true
		return changeCounter
	}

	if hash != lastHash {
		lastHash = hash
		changeCounter++
	}

	return changeCounter
}

// getClipboardType checks what type of content is on the clipboard
func getClipboardType() ContentType {
	detectTools()

	var cmd *exec.Cmd
	if useWayland && hasWlPaste {
		cmd = exec.Command("wl-paste", "--list-types")
	} else if hasXclip {
		cmd = exec.Command("xclip", "-selection", "clipboard", "-t", "TARGETS", "-o")
	} else {
		return ContentText
	}

	out, err := cmd.Output()
	if err != nil {
		return ContentText
	}

	types := string(out)
	if strings.Contains(types, "image/png") || strings.Contains(types, "image/jpeg") || strings.Contains(types, "image/tiff") {
		return ContentImage
	}
	return ContentText
}

// saveClipboardImage saves the clipboard image to a temp file and returns the path
func saveClipboardImage() (string, error) {
	detectTools()

	tmpDir := os.TempDir()
	imagePath := filepath.Join(tmpDir, "blabber-screenshot.png")

	var cmd *exec.Cmd
	if useWayland && hasWlPaste {
		cmd = exec.Command("wl-paste", "-t", "image/png")
	} else if hasXclip {
		cmd = exec.Command("xclip", "-selection", "clipboard", "-t", "image/png", "-o")
	} else {
		return "", os.ErrNotExist
	}

	out, err := cmd.Output()
	if err != nil {
		return "", err
	}

	if len(out) == 0 {
		return "", os.ErrNotExist
	}

	if err := os.WriteFile(imagePath, out, 0644); err != nil {
		return "", err
	}

	return imagePath, nil
}

// GetSelectedText reads the currently selected text via the X11/Wayland
// PRIMARY selection. On Linux, highlighting text automatically populates
// the PRIMARY selection — no keystroke simulation needed.
func GetSelectedText() string {
	detectTools()

	var cmd *exec.Cmd
	if useWayland && hasWlPaste {
		cmd = exec.Command("wl-paste", "--primary", "--no-newline")
	} else if hasXclip {
		cmd = exec.Command("xclip", "-selection", "primary", "-o")
	} else if hasXsel {
		cmd = exec.Command("xsel", "--primary", "--output")
	} else {
		return ""
	}

	out, err := cmd.Output()
	if err == nil && len(out) > 0 {
		return strings.TrimSpace(string(out))
	}
	return ""
}

// CopyToClipboard copies text to the CLIPBOARD selection (so the user
// gets a normal clipboard copy alongside the blabber trigger).
func CopyToClipboard(text string) {
	if text == "" {
		return
	}
	setClipboard(text)
}
