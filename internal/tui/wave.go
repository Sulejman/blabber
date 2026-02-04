package tui

import (
	"fmt"
	"math"
	"math/rand"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Braille patterns for smooth wave rendering.
// Each braille char is a 2x4 dot grid (2 columns, 4 rows).
// We sample two adjacent values and map them to dot rows.
//
// Braille base: 0x2800
// Dot positions:  col0  col1
//   row0:         0x01  0x08
//   row1:         0x02  0x10
//   row2:         0x04  0x20
//   row3:         0x40  0x80

func brailleChar(left, right float64) rune {
	b := rune(0x2800)
	// Map 0..1 to 0..4 filled dots from bottom
	l := int(left * 4.0)
	r := int(right * 4.0)
	if l > 4 {
		l = 4
	}
	if r > 4 {
		r = 4
	}

	// Left column dots (bottom to top: row3, row2, row1, row0)
	leftDots := [4]rune{0x40, 0x04, 0x02, 0x01}
	for i := 0; i < l; i++ {
		b |= leftDots[i]
	}
	// Right column dots
	rightDots := [4]rune{0x80, 0x20, 0x10, 0x08}
	for i := 0; i < r; i++ {
		b |= rightDots[i]
	}
	return b
}

// sample evaluates a wave function at position x (0..1) and returns 0..1
type waveFunc func(x float64) float64

func renderBraille(width int, fn waveFunc) string {
	var result strings.Builder
	// Each braille char covers 2 sample positions
	chars := width
	for i := 0; i < chars; i++ {
		xL := float64(i*2) / float64(chars*2)
		xR := float64(i*2+1) / float64(chars*2)
		vL := clamp01(fn(xL))
		vR := clamp01(fn(xR))
		result.WriteRune(brailleChar(vL, vR))
	}
	return result.String()
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func isVowel(c byte) bool {
	c = c | 0x20
	return c == 'a' || c == 'e' || c == 'i' || c == 'o' || c == 'u'
}

// generateCalmWave creates a gentle, slow-moving sine wave.
func (m *model) generateCalmWave(width int) string {
	return renderBraille(width, func(x float64) float64 {
		t := x * 2 * math.Pi
		val := math.Sin(t*2+m.phase*0.5) + math.Sin(t*3+m.phase*0.3)*0.3
		return (val + 1.3) / 3.0
	})
}

// generatePulseWave creates a pulsing wave for detection.
func (m *model) generatePulseWave(width int) string {
	pulse := (math.Sin(m.phase*2) + 1) / 2
	return renderBraille(width, func(x float64) float64 {
		t := x * 2 * math.Pi
		val := math.Sin(t*3 + m.phase)
		return (val + 1) / 2 * (0.5 + pulse*0.5)
	})
}

// generateVibratingWave creates an energetic, vibrating wave for analysis.
func (m *model) generateVibratingWave(width int) string {
	return renderBraille(width, func(x float64) float64 {
		t := x * 2 * math.Pi
		val := math.Sin(t*4 + m.phase*2)
		val += math.Sin(t*7+m.phase*3) * 0.5
		val += math.Sin(t*11+m.phase*5) * 0.3
		val += (rand.Float64() - 0.5) * 0.3
		return (val + 2) / 4
	})
}

// generateThinkingWave creates a pulsing, flowing wave for thinking.
func (m *model) generateThinkingWave(width int) string {
	breath := (math.Sin(m.phase*0.5) + 1) / 2
	return renderBraille(width, func(x float64) float64 {
		t := x * 2 * math.Pi
		val := math.Sin(t*3+m.phase*1.5) + math.Sin(t*5+m.phase*2)*0.4
		return (val + 1.4) / 2.8 * (0.6 + breath*0.4)
	})
}

// generateSpeechWave creates a dynamic wave that simulates speech patterns.
func (m *model) generateSpeechWave(width int) string {
	textLen := len(m.speechText)
	if textLen == 0 {
		textLen = 1
	}
	energy := (math.Sin(m.speechPhase*1.5) + 1) / 2
	return renderBraille(width, func(x float64) float64 {
		val := math.Sin(x*4*math.Pi + m.speechPhase*2)
		textPos := int(x * float64(textLen))
		if textPos < textLen {
			ch := m.speechText[textPos]
			if isVowel(ch) {
				val += 0.5 * math.Sin(m.speechPhase*4)
			} else if ch == ' ' || ch == '.' || ch == ',' {
				val *= 0.3
			} else {
				val += 0.3 * math.Sin(m.speechPhase*3)
			}
		}
		val *= 0.5 + energy*0.5
		val += (rand.Float64() - 0.5) * 0.15
		val = (val + 1.5) / 3
		if val < 0.08 {
			val = 0.08
		}
		return val
	})
}

// generateErrorWave creates a jagged, unsettled wave for errors.
func (m *model) generateErrorWave(width int) string {
	return renderBraille(width, func(x float64) float64 {
		t := x * 2 * math.Pi
		val := math.Sin(t*6 + m.phase*3)
		if rand.Float64() > 0.85 {
			val = 1.0
		}
		return (val + 1) / 2
	})
}

// generateVUMeter renders a VU meter bar for audio recording.
func (m *model) generateVUMeter(width int) string {
	level := m.audioLevel
	if level < 0 {
		level = 0
	}
	if level > 1 {
		level = 1
	}

	meterWidth := 30
	if meterWidth > width-10 {
		meterWidth = width - 10
	}
	if meterWidth < 5 {
		meterWidth = 5
	}

	filled := int(level * float32(meterWidth))
	if filled > meterWidth {
		filled = meterWidth
	}

	// Use braille for the VU meter too — filled dots vs empty
	var bar strings.Builder
	for i := 0; i < meterWidth; i++ {
		if i < filled {
			bar.WriteRune('⣿') // all 8 dots
		} else {
			bar.WriteRune('⠂') // single dim dot
		}
	}

	var style lipgloss.Style
	if level > 0.7 {
		style = waveRed
	} else if level > 0.4 {
		style = waveYellow
	} else {
		style = waveGreen
	}

	return style.Render(bar.String()) + dimStyle.Render(fmt.Sprintf(" %.0f%%", level*100))
}
