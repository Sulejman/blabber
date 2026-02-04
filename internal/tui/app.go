package tui

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"
)

// App wraps the Bubble Tea program and provides the same API
// that daemon.go expects (SetState, Log, ShowAudioLevel, etc.).
type App struct {
	program *tea.Program
	enabled bool
	done    chan struct{} // closed when the TUI program exits
}

// New creates a new App. It checks whether stdout is a terminal.
func New() *App {
	enabled := term.IsTerminal(int(os.Stdout.Fd()))
	return &App{
		enabled: enabled,
		done:    make(chan struct{}),
	}
}

// SetEnabled enables or disables the TUI.
func (a *App) SetEnabled(enabled bool) {
	a.enabled = enabled
}

// Start creates and runs the Bubble Tea program in a goroutine.
func (a *App) Start() {
	if !a.enabled {
		return
	}
	m := newModel()
	a.program = tea.NewProgram(m, tea.WithAltScreen())
	go func() {
		if _, err := a.program.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "TUI error: %v\n", err)
		}
		close(a.done)
	}()
}

// Stop quits the program and waits for it to exit.
func (a *App) Stop() {
	if a.program == nil {
		return
	}
	a.program.Quit()
	a.program.Wait()
}

// Done returns a channel that is closed when the TUI exits
// (e.g. user pressed ctrl+c or esc).
func (a *App) Done() <-chan struct{} {
	return a.done
}

// SetState updates the wave state and optional message.
func (a *App) SetState(state State, message string) {
	if a.program == nil {
		return
	}
	a.program.Send(stateMsg{state: state, message: message})
}

// SetFile updates the last-modified filename shown in the header.
func (a *App) SetFile(file string) {
	if a.program == nil {
		return
	}
	a.program.Send(fileMsg{name: file})
}

// Log appends a system-level (dim) message to the log area.
// Falls back to fmt.Println when the TUI is disabled.
func (a *App) Log(format string, args ...any) {
	a.log(LogSystem, format, args...)
}

// LogAction logs a user-triggered action (cyan ▶) — e.g. "Double-copy detected", "Screenshot detected".
func (a *App) LogAction(format string, args ...any) {
	a.log(LogAction, format, args...)
}

// LogUser logs something the user said or copied (green ◆).
func (a *App) LogUser(format string, args ...any) {
	a.log(LogUser, format, args...)
}

// LogBlabber logs blabber's spoken response (yellow ◇).
func (a *App) LogBlabber(format string, args ...any) {
	a.log(LogBlabber, format, args...)
}

// LogError logs an error (red ✗).
func (a *App) LogError(format string, args ...any) {
	a.log(LogError, format, args...)
}

func (a *App) log(cat LogCategory, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if a.program == nil {
		fmt.Println(msg)
		return
	}
	a.program.Send(logMsg{text: msg, category: cat})
}

// ShowAudioLevel updates the VU meter level (0.0–1.0).
func (a *App) ShowAudioLevel(level float32) {
	if a.program == nil {
		return
	}
	a.program.Send(audioLevelMsg{level: level})
}

// SetComponentInfo populates the header with component details.
func (a *App) SetComponentInfo(ttsName, llmName, mode, watchDir string) {
	if a.program == nil {
		return
	}
	a.program.Send(componentInfoMsg{
		ttsName:  ttsName,
		llmName:  llmName,
		mode:     mode,
		watchDir: watchDir,
	})
}
