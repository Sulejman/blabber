//go:build darwin

// Package hotkey provides global hotkey detection for macOS.
package hotkey

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework CoreGraphics -framework CoreFoundation -framework ApplicationServices -framework Foundation

int checkAccessibility(void);
int requestAccessibility(void);
int startEventTap(void);
void runEventLoop(void);
void stopEventTap(void);
*/
import "C"

import (
	"context"
	"runtime"
	"sync"
)

// Listener monitors for Cmd+Option key press/release events
type Listener struct {
	mu        sync.Mutex
	onPress   func()
	onRelease func()
	running   bool
}

// Global callback handler (C can't call Go methods directly)
var (
	globalMu        sync.Mutex
	globalOnPress   func()
	globalOnRelease func()
)

//export goModifierCallback
func goModifierCallback(pressed C.int) {
	globalMu.Lock()
	onPress := globalOnPress
	onRelease := globalOnRelease
	globalMu.Unlock()

	if pressed == 1 {
		if onPress != nil {
			go onPress()
		}
	} else {
		if onRelease != nil {
			go onRelease()
		}
	}
}

// NewListener creates a new hotkey listener
func NewListener(onPress, onRelease func()) *Listener {
	return &Listener{
		onPress:   onPress,
		onRelease: onRelease,
	}
}

// SetCopyHandler is a no-op on macOS (clipboard monitoring handles copy detection).
func (l *Listener) SetCopyHandler(handler func()) {}

// CheckAccessibility returns true if accessibility permission is granted
func CheckAccessibility() bool {
	return C.checkAccessibility() == 1
}

// RequestAccessibility prompts the user for accessibility permission
// Returns true if permission is granted
func RequestAccessibility() bool {
	return C.requestAccessibility() == 1
}

// Listen starts listening for Right Option key events. Blocks until context is cancelled.
func (l *Listener) Listen(ctx context.Context) error {
	l.mu.Lock()
	if l.running {
		l.mu.Unlock()
		return nil
	}
	l.running = true
	l.mu.Unlock()

	// Check/request accessibility permission
	if !CheckAccessibility() {
		// This will show the system prompt
		RequestAccessibility()
		// Give user time to grant permission
		if !CheckAccessibility() {
			l.mu.Lock()
			l.running = false
			l.mu.Unlock()
			return &AccessibilityError{}
		}
	}

	// Set global callbacks
	globalMu.Lock()
	globalOnPress = l.onPress
	globalOnRelease = l.onRelease
	globalMu.Unlock()

	// Start event tap and run loop on a single OS-thread-locked goroutine.
	// CoreFoundation run loops are per-thread, so startEventTap() and
	// runEventLoop() must execute on the same OS thread.
	errCh := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)

		if ret := C.startEventTap(); ret != 0 {
			errCh <- &AccessibilityError{}
			return
		}
		errCh <- nil

		// Blocks until CFRunLoopStop is called from stopEventTap
		C.runEventLoop()
	}()

	// Wait for startup result
	if err := <-errCh; err != nil {
		l.mu.Lock()
		l.running = false
		l.mu.Unlock()
		return err
	}

	// Wait for context cancellation
	<-ctx.Done()

	// Stop event tap — safe from any thread because C code uses stored run loop ref
	C.stopEventTap()
	<-done

	l.mu.Lock()
	l.running = false
	l.mu.Unlock()

	globalMu.Lock()
	globalOnPress = nil
	globalOnRelease = nil
	globalMu.Unlock()

	return nil
}

// AccessibilityError indicates that accessibility permissions are needed
type AccessibilityError struct{}

func (e *AccessibilityError) Error() string {
	return "accessibility permission required: enable in System Preferences > Security & Privacy > Privacy > Accessibility"
}

// IsAccessibilityError checks if the error is an accessibility permission error
func IsAccessibilityError(err error) bool {
	_, ok := err.(*AccessibilityError)
	return ok
}
