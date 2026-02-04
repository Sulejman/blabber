package tui

import "github.com/charmbracelet/lipgloss"

// Wave colors matching the original ANSI palette.
var (
	waveGreen   = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	waveCyan    = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	waveBlue    = lipgloss.NewStyle().Foreground(lipgloss.Color("4"))
	waveMagenta = lipgloss.NewStyle().Foreground(lipgloss.Color("5"))
	waveYellow  = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	waveRed     = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))

	dimStyle   = lipgloss.NewStyle().Faint(true)
	titleStyle = lipgloss.NewStyle().Bold(true)

	dotGreen   = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	dotCyan    = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	dotBlue    = lipgloss.NewStyle().Foreground(lipgloss.Color("4"))
	dotMagenta = lipgloss.NewStyle().Foreground(lipgloss.Color("5"))
	dotYellow  = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	dotRed     = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))

	// Log entry styles per category.
	logSystemStyle  = lipgloss.NewStyle().Faint(true)                            // grey/dim
	logActionStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))        // cyan
	logUserStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))        // green
	logBlabberStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))        // yellow
	logErrorStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true) // red bold
)
