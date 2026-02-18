//go:build linux

// Package hotkey provides global hotkey detection for Linux via evdev.
// Requires the user to be in the 'input' group to read /dev/input/event* devices.
package hotkey

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	// evdev event types
	evKey = 0x01

	// evdev key codes
	keyRightAlt  = 100 // KEY_RIGHTALT (push-to-talk)
	keyLeftMeta   = 125 // KEY_LEFTMETA (Super/Win)
	keyRightMeta  = 126 // KEY_RIGHTMETA (Super/Win)
	keyC          = 46  // KEY_C

	// evdev key values
	keyRelease = 0
	keyPress   = 1

	// Linux input constants (from <linux/input.h>)
	evMax  = 0x1f  // EV_MAX
	keyMax = 0x2ff // KEY_MAX
)

// inputEvent matches the Linux struct input_event layout.
type inputEvent struct {
	Time  unix.Timeval
	Type  uint16
	Code  uint16
	Value int32
}

var inputEventSize = int(unsafe.Sizeof(inputEvent{}))

// Field offsets within inputEvent
var (
	offsetType  = int(unsafe.Offsetof(inputEvent{}.Type))
	offsetCode  = int(unsafe.Offsetof(inputEvent{}.Code))
	offsetValue = int(unsafe.Offsetof(inputEvent{}.Value))
)

// Listener monitors for Right Alt key press/release events and Super+C via evdev
type Listener struct {
	mu        sync.Mutex
	onPress   func()
	onRelease func()
	onCopy    func() // Called on Super+C
	running   bool
}

// NewListener creates a new hotkey listener
func NewListener(onPress, onRelease func()) *Listener {
	return &Listener{
		onPress:   onPress,
		onRelease: onRelease,
	}
}

// SetCopyHandler sets the callback for Super+C (clipboard trigger on Linux).
func (l *Listener) SetCopyHandler(handler func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.onCopy = handler
}

// CheckAccessibility returns true if the user can read evdev input devices
func CheckAccessibility() bool {
	matches, err := filepath.Glob("/dev/input/event*")
	if err != nil || len(matches) == 0 {
		return false
	}
	for _, dev := range matches {
		f, err := os.Open(dev)
		if err == nil {
			f.Close()
			return true
		}
	}
	return false
}

// RequestAccessibility is a no-op on Linux; prints a hint instead
func RequestAccessibility() bool {
	if CheckAccessibility() {
		return true
	}
	fmt.Fprintf(os.Stderr, "hotkey: add your user to the 'input' group: sudo usermod -aG input $USER (then re-login)\n")
	return false
}

// AccessibilityError indicates that input device permissions are needed
type AccessibilityError struct{}

func (e *AccessibilityError) Error() string {
	return "input device permission required: add user to 'input' group (sudo usermod -aG input $USER) and re-login"
}

// IsAccessibilityError checks if the error is an accessibility permission error
func IsAccessibilityError(err error) bool {
	_, ok := err.(*AccessibilityError)
	return ok
}

// isKeyboardDevice checks if an evdev device is a keyboard by testing
// if it supports EV_KEY events and common keyboard keys.
func isKeyboardDevice(fd int) bool {
	evBitsLen := (evMax + 7) / 8
	evBits := make([]byte, evBitsLen)
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd),
		uintptr(eviocgbit(0, evBitsLen)), uintptr(unsafe.Pointer(&evBits[0])))
	if errno != 0 {
		return false
	}
	if evBits[evKey/8]&(1<<(evKey%8)) == 0 {
		return false
	}

	keyBitsLen := (keyMax + 7) / 8
	keyBits := make([]byte, keyBitsLen)
	_, _, errno = unix.Syscall(unix.SYS_IOCTL, uintptr(fd),
		uintptr(eviocgbit(evKey, keyBitsLen)), uintptr(unsafe.Pointer(&keyBits[0])))
	if errno != 0 {
		return false
	}

	// Must support KEY_A (30) and KEY_RIGHTALT (100) to be a keyboard
	keyA := 30
	if keyBits[keyA/8]&(1<<(uint(keyA)%8)) == 0 {
		return false
	}
	if keyBits[keyRightAlt/8]&(1<<(uint(keyRightAlt)%8)) == 0 {
		return false
	}

	return true
}

// eviocgbit constructs the EVIOCGBIT ioctl number
func eviocgbit(ev, length int) uint {
	return 2<<30 | uint(length)<<16 | 'E'<<8 | 0x20 + uint(ev)
}

// findKeyboardDevices returns paths to keyboard input devices
func findKeyboardDevices() []string {
	matches, err := filepath.Glob("/dev/input/event*")
	if err != nil {
		return nil
	}

	var keyboards []string
	for _, dev := range matches {
		f, err := os.Open(dev)
		if err != nil {
			continue
		}
		if isKeyboardDevice(int(f.Fd())) {
			keyboards = append(keyboards, dev)
		}
		f.Close()
	}

	// Fallback: if ioctl detection found nothing, try all readable event devices
	if len(keyboards) == 0 {
		for _, dev := range matches {
			if f, err := os.Open(dev); err == nil {
				keyboards = append(keyboards, dev)
				f.Close()
			}
		}
	}

	return keyboards
}

// Listen starts listening for hotkey events. Blocks until context is cancelled.
// Detects: Right Alt press/release (push-to-talk), Super+C (copy trigger).
func (l *Listener) Listen(ctx context.Context) error {
	l.mu.Lock()
	if l.running {
		l.mu.Unlock()
		return nil
	}
	l.running = true
	l.mu.Unlock()

	defer func() {
		l.mu.Lock()
		l.running = false
		l.mu.Unlock()
	}()

	if !CheckAccessibility() {
		RequestAccessibility()
		if !CheckAccessibility() {
			return &AccessibilityError{}
		}
	}

	keyboards := findKeyboardDevices()
	if len(keyboards) == 0 {
		return fmt.Errorf("no keyboard input devices found")
	}

	var wg sync.WaitGroup
	eventCh := make(chan inputEvent, 32)

	subCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	for _, devPath := range keyboards {
		f, err := os.Open(devPath)
		if err != nil {
			continue
		}

		wg.Add(1)
		go func(f *os.File) {
			defer wg.Done()
			defer f.Close()

			buf := make([]byte, inputEventSize)
			for {
				select {
				case <-subCtx.Done():
					return
				default:
				}

				n, err := f.Read(buf)
				if err != nil {
					return
				}
				if n < inputEventSize {
					continue
				}

				var ev inputEvent
				ev.Type = binary.LittleEndian.Uint16(buf[offsetType:])
				ev.Code = binary.LittleEndian.Uint16(buf[offsetCode:])
				ev.Value = int32(binary.LittleEndian.Uint32(buf[offsetValue:]))

				if ev.Type != evKey {
					continue
				}

				// Forward key events we care about
				switch ev.Code {
				case keyRightAlt, keyLeftMeta, keyRightMeta, keyC:
					select {
					case eventCh <- ev:
					case <-subCtx.Done():
						return
					}
				}
			}
		}(f)
	}

	go func() {
		wg.Wait()
		close(eventCh)
	}()

	// Track modifier state for combo detection
	superHeld := false

	for {
		select {
		case <-ctx.Done():
			cancel()
			return nil
		case ev, ok := <-eventCh:
			if !ok {
				return nil
			}

			switch ev.Code {
			case keyRightAlt:
				switch ev.Value {
				case keyPress:
					if l.onPress != nil {
						go l.onPress()
					}
				case keyRelease:
					if l.onRelease != nil {
						go l.onRelease()
					}
				}

			case keyLeftMeta, keyRightMeta:
				superHeld = ev.Value == keyPress

			case keyC:
				if ev.Value == keyPress && superHeld {
					l.mu.Lock()
					handler := l.onCopy
					l.mu.Unlock()
					if handler != nil {
						go handler()
					}
				}
			}
		}
	}
}
