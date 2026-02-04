package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	headerHeight = 9
	waveHeight   = 1
	tickInterval = 50 * time.Millisecond
)

// logEntry is a single line in the scrollable log with a category for coloring.
type logEntry struct {
	text     string
	category LogCategory
}

// model is the Bubble Tea model for the fullscreen TUI.
type model struct {
	// Header info
	ttsName  string
	llmName  string
	mode     string
	watchDir string

	// Wave state
	state       State
	message     string
	phase       float64
	speechPhase float64
	speechText  string

	// Log viewport
	viewport viewport.Model
	entries  []logEntry

	// Audio VU meter
	audioLevel float32

	// Terminal dimensions
	width  int
	height int

	// Last modified file
	lastFile string

	quitting bool
}

func newModel() model {
	vp := viewport.New(80, 10)
	vp.SetContent("")
	return model{
		state:    StateWatching,
		viewport: vp,
		entries:  make([]logEntry, 0),
		ttsName:  "...",
		llmName:  "...",
		mode:     "...",
		watchDir: ".",
	}
}

func (m model) Init() tea.Cmd {
	return tick()
}

func tick() tea.Cmd {
	return tea.Tick(tickInterval, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		vpHeight := m.height - headerHeight - waveHeight
		if vpHeight < 1 {
			vpHeight = 1
		}
		m.viewport.Width = m.width
		m.viewport.Height = vpHeight
		m.viewport.SetContent(m.renderLogContent())
		return m, nil

	case tickMsg:
		m.phase += 0.15
		m.speechPhase += 0.3
		// Decay VU meter when not actively recording
		if m.audioLevel > 0 {
			m.audioLevel *= 0.85
			if m.audioLevel < 0.01 {
				m.audioLevel = 0
			}
		}
		return m, tick()

	case stateMsg:
		m.state = msg.state
		if msg.message != "" {
			m.message = msg.message
			if msg.state == StateSpeaking {
				m.speechText = msg.message
				m.speechPhase = 0
			}
		}
		return m, nil

	case logMsg:
		m.entries = append(m.entries, logEntry{text: msg.text, category: msg.category})
		// Keep max 500 entries
		if len(m.entries) > 500 {
			m.entries = m.entries[len(m.entries)-500:]
		}
		atBottom := m.viewport.AtBottom()
		m.viewport.SetContent(m.renderLogContent())
		if atBottom {
			m.viewport.GotoBottom()
		}
		return m, nil

	case audioLevelMsg:
		m.audioLevel = msg.level
		return m, nil

	case fileMsg:
		m.lastFile = msg.name
		return m, nil

	case componentInfoMsg:
		m.ttsName = msg.ttsName
		m.llmName = msg.llmName
		m.mode = msg.mode
		m.watchDir = msg.watchDir
		return m, nil

	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyCtrlC, tea.KeyEsc:
			m.quitting = true
			return m, tea.Quit
		}
		// Let the viewport handle pgup/pgdn/scrolling
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		return m, cmd
	}

	return m, nil
}

// renderLogContent builds the full styled text for the viewport.
func (m model) renderLogContent() string {
	if len(m.entries) == 0 {
		return dimStyle.Render("  Waiting for activity...")
	}
	var out []string
	for _, e := range m.entries {
		out = append(out, renderEntry(e, m.width)...)
	}
	return strings.Join(out, "\n")
}

// renderEntry returns one or more wrapped lines for a log entry.
func renderEntry(e logEntry, termWidth int) []string {
	var prefix string
	var style lipgloss.Style

	switch e.category {
	case LogAction:
		prefix = "  ▶ "
		style = logActionStyle
	case LogUser:
		prefix = "  ◆ "
		style = logUserStyle
	case LogBlabber:
		prefix = "  ◇ "
		style = logBlabberStyle
	case LogError:
		prefix = "  ✗ "
		style = logErrorStyle
	default:
		prefix = "    "
		style = logSystemStyle
	}

	// Wrap the text to fit the terminal, with continuation indent
	contentWidth := termWidth - 6 // prefix is 4 chars + 2 margin
	if contentWidth < 20 {
		contentWidth = 20
	}

	wrapped := softWrap(e.text, contentWidth)
	lines := make([]string, len(wrapped))
	for i, line := range wrapped {
		if i == 0 {
			lines[i] = style.Render(prefix + line)
		} else {
			lines[i] = style.Render("      " + line) // continuation indent
		}
	}
	return lines
}

// softWrap breaks text into lines of at most width characters, splitting on spaces.
func softWrap(text string, width int) []string {
	if width <= 0 || len(text) <= width {
		return []string{text}
	}
	var lines []string
	for len(text) > 0 {
		if len(text) <= width {
			lines = append(lines, text)
			break
		}
		// Find last space within width
		cut := width
		if idx := strings.LastIndex(text[:cut], " "); idx > 0 {
			cut = idx
		}
		lines = append(lines, text[:cut])
		text = strings.TrimLeft(text[cut:], " ")
	}
	return lines
}

func (m model) View() string {
	if m.quitting || m.width == 0 {
		return ""
	}

	header := m.renderHeader()
	wave := m.renderWaveBar()

	return lipgloss.JoinVertical(lipgloss.Left,
		header,
		m.viewport.View(),
		wave,
	)
}

func (m model) renderHeader() string {
	var sb strings.Builder

	// Title
	sb.WriteString("\n")
	sb.WriteString("  " + titleStyle.Render("Blabber") + " - Your Coding Buddy\n")
	sb.WriteString("\n")

	// Component status
	ttsColor := dotGreen
	if m.ttsName != "kokoro" {
		ttsColor = dotYellow
	}
	llmColor := dotGreen
	if m.llmName == "none" {
		llmColor = dotRed
	} else if m.llmName == "API" {
		llmColor = dotYellow
	}

	sb.WriteString(fmt.Sprintf("  %s TTS: %-12s  %s LLM: %-12s  %s Mode: %s\n",
		ttsColor.Render("●"), m.ttsName,
		llmColor.Render("●"), m.llmName,
		dotGreen.Render("●"), m.mode))

	// Truncate watchDir if too long
	dir := m.watchDir
	maxDirLen := m.width - 10
	if maxDirLen > 0 && len(dir) > maxDirLen {
		dir = "..." + dir[len(dir)-maxDirLen+3:]
	}
	sb.WriteString(fmt.Sprintf("  %s Dir: %s\n", dotGreen.Render("●"), dir))

	// Wave legend
	sb.WriteString("\n")
	sb.WriteString("  " + dimStyle.Render("Wave:") + " " +
		dotGreen.Render("⣾") + dimStyle.Render(" calm") + "  " +
		dotCyan.Render("⣾") + dimStyle.Render(" detected") + "  " +
		dotBlue.Render("⣾") + dimStyle.Render(" analyzing") + "  " +
		dotMagenta.Render("⣾") + dimStyle.Render(" thinking") + "  " +
		dotYellow.Render("⣾") + dimStyle.Render(" speaking") + "\n")

	// Tips
	sb.WriteString("  " + dimStyle.Render("Tips: Hold Right Option to speak | Double-copy to analyze | Ctrl+C / Esc to quit") + "\n")

	sb.WriteString("\n")

	return sb.String()
}

func (m model) renderWaveBar() string {
	// If recording, show VU meter instead
	if m.audioLevel > 0.01 {
		vu := m.generateVUMeter(m.width)
		return " " + vu
	}

	statusLabel := ""
	waveWidth := m.width - 14
	if waveWidth < 20 {
		waveWidth = 20
	}

	var wave string
	var style lipgloss.Style

	switch m.state {
	case StateIdle, StateWatching:
		wave = m.generateCalmWave(waveWidth)
		style = waveGreen
		statusLabel = " watching"
	case StateDetected:
		wave = m.generatePulseWave(waveWidth)
		style = waveCyan
		statusLabel = " detected"
	case StateAnalyzing:
		wave = m.generateVibratingWave(waveWidth)
		style = waveBlue
		statusLabel = " analyzing"
	case StateThinking:
		wave = m.generateThinkingWave(waveWidth)
		style = waveMagenta
		statusLabel = " thinking"
	case StateSpeaking:
		wave = m.generateSpeechWave(waveWidth)
		style = waveYellow
		statusLabel = " speaking"
	case StateError:
		wave = m.generateErrorWave(waveWidth)
		style = waveRed
		statusLabel = " error"
	}

	return " " + style.Render(wave) + dimStyle.Render(statusLabel)
}
