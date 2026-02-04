package watcher

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// FileEvent represents a file change event
type FileEvent struct {
	Path            string
	Operation       Operation
	Content         []byte
	PreviousContent []byte // Previous content for diff detection
	Timestamp       time.Time
}

// Operation represents the type of file operation
type Operation int

const (
	OpCreate Operation = iota
	OpWrite
	OpRemove
	OpRename
)

func (o Operation) String() string {
	return []string{"Create", "Write", "Remove", "Rename"}[o]
}

// Watcher watches directories for file changes
type Watcher struct {
	fsWatcher    *fsnotify.Watcher
	filter       *Filter
	events       chan FileEvent
	errors       chan error
	done         chan struct{} // signals processEvents goroutine has exited
	mu           sync.Mutex
	watchedDirs  map[string]bool
	fileContents map[string][]byte // Track previous content for diffs
}

// New creates a new file watcher
func New(ignorePatterns, watchExtensions []string) (*Watcher, error) {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	return &Watcher{
		fsWatcher:    fsw,
		filter:       NewFilter(ignorePatterns, watchExtensions),
		events:       make(chan FileEvent, 100),
		errors:       make(chan error, 10),
		done:         make(chan struct{}),
		watchedDirs:  make(map[string]bool),
		fileContents: make(map[string][]byte),
	}, nil
}

// Watch starts watching a directory recursively
func (w *Watcher) Watch(ctx context.Context, rootDir string) error {
	// Resolve to absolute path
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return err
	}

	// Walk directory and add all subdirectories
	err = filepath.Walk(absRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // Skip inaccessible paths
		}
		if info.IsDir() && !w.filter.ShouldIgnoreDir(path) {
			w.addDir(path)
		}
		return nil
	})
	if err != nil {
		return err
	}

	// Start event processing goroutine
	go w.processEvents(ctx)

	return nil
}

// Events returns the channel of file events
func (w *Watcher) Events() <-chan FileEvent {
	return w.events
}

// Errors returns the error channel
func (w *Watcher) Errors() <-chan error {
	return w.errors
}

// Close stops the watcher. It closes the underlying fsnotify watcher first,
// which causes processEvents to exit, then waits for it to finish.
// The events and errors channels are left open and will be GC'd.
func (w *Watcher) Close() error {
	err := w.fsWatcher.Close()
	<-w.done // wait for processEvents goroutine to exit
	return err
}

// WatchedDirs returns the list of watched directories
func (w *Watcher) WatchedDirs() []string {
	w.mu.Lock()
	defer w.mu.Unlock()

	dirs := make([]string, 0, len(w.watchedDirs))
	for dir := range w.watchedDirs {
		dirs = append(dirs, dir)
	}
	return dirs
}

func (w *Watcher) addDir(path string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !w.watchedDirs[path] {
		if err := w.fsWatcher.Add(path); err == nil {
			w.watchedDirs[path] = true
		}
	}
}

func (w *Watcher) processEvents(ctx context.Context) {
	defer close(w.done)
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-w.fsWatcher.Events:
			if !ok {
				return
			}
			w.handleFsEvent(event)
		case err, ok := <-w.fsWatcher.Errors:
			if !ok {
				return
			}
			select {
			case w.errors <- err:
			default:
			}
		}
	}
}

func (w *Watcher) handleFsEvent(event fsnotify.Event) {
	// Skip if filtered
	if w.filter.ShouldIgnore(event.Name) {
		return
	}

	// Handle new directories
	if event.Op&fsnotify.Create == fsnotify.Create {
		if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
			if !w.filter.ShouldIgnoreDir(event.Name) {
				w.addDir(event.Name)
			}
		}
	}

	// Only process Write events (saves)
	if event.Op&fsnotify.Write != fsnotify.Write {
		return
	}

	// Skip directories
	info, err := os.Stat(event.Name)
	if err != nil || info.IsDir() {
		return
	}

	// Read file content for analysis
	content, err := os.ReadFile(event.Name)
	if err != nil {
		return
	}

	// Get previous content for diff detection
	w.mu.Lock()
	previousContent := w.fileContents[event.Name]
	w.fileContents[event.Name] = content
	w.mu.Unlock()

	fileEvent := FileEvent{
		Path:            event.Name,
		Operation:       OpWrite,
		Content:         content,
		PreviousContent: previousContent,
		Timestamp:       time.Now(),
	}

	// Warn if event channel is nearly full
	if len(w.events) >= cap(w.events)-5 {
		select {
		case w.errors <- fmt.Errorf("event channel nearly full (%d/%d), events may be dropped", len(w.events), cap(w.events)):
		default:
		}
	}

	// Non-blocking send
	select {
	case w.events <- fileEvent:
	default:
		// Drop event if channel full (backpressure)
	}
}
