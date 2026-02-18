//go:build darwin

package clipboard

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// getClipboard reads the system clipboard text
func getClipboard() string {
	cmd := exec.Command("pbpaste")
	out, err := cmd.Output()
	if err == nil && len(out) > 0 {
		return strings.TrimSpace(string(out))
	}
	return ""
}

// setClipboard sets the system clipboard content
func setClipboard(content string) {
	cmd := exec.Command("pbcopy")
	cmd.Stdin = strings.NewReader(content)
	cmd.Run()
}

// clearClipboard clears the system clipboard
func clearClipboard() {
	cmd := exec.Command("osascript", "-e", `set the clipboard to ""`)
	cmd.Run()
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

// CopyToClipboard copies text to the system clipboard.
func CopyToClipboard(text string) {
	if text == "" {
		return
	}
	setClipboard(text)
}
