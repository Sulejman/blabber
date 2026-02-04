package tts

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Speaker is the interface for text-to-speech
type Speaker interface {
	// Speak generates and plays speech asynchronously.
	// Returns a channel that is closed when playback completes or is stopped.
	Speak(message string) (<-chan struct{}, error)
	Stop() // Stop current speech and wait for playback to finish
	Available() bool
	Name() string
	Close()
}

// Config holds TTS settings
type Config struct {
	Enabled bool
	Speed   float64
}

// NewSpeaker creates the TTS speaker
// Priority: Native Kokoro (Go) > Python Sherpa/Kokoro > macOS say
func NewSpeaker(cfg Config) Speaker {
	// Try native Kokoro first (fast, local, no Python dependency)
	kokoro := NewKokoroSpeaker(cfg)
	if kokoro.Available() {
		return kokoro
	}

	// Fall back to Python-based Sherpa/Kokoro
	sherpa := NewSherpaSpeaker(cfg)
	if sherpa.Available() {
		return sherpa
	}

	// Fall back to macOS say
	return &MacSpeaker{cfg: cfg}
}

// SherpaSpeaker uses sherpa-onnx with Kokoro model via Python script (legacy)
type SherpaSpeaker struct {
	cfg        Config
	scriptPath string
}

// NewSherpaSpeaker creates a sherpa-onnx based TTS speaker (Python version)
func NewSherpaSpeaker(cfg Config) *SherpaSpeaker {
	speaker := &SherpaSpeaker{cfg: cfg}

	// Find the sherpa-tts.py script
	possiblePaths := []string{
		filepath.Join(getBlabberRoot(), "scripts", "sherpa-tts.py"),
		filepath.Join(os.Getenv("HOME"), ".local", "bin", "sherpa-tts.py"),
		"/opt/homebrew/bin/sherpa-tts.py",
		"/usr/local/bin/sherpa-tts.py",
	}

	for _, p := range possiblePaths {
		if _, err := os.Stat(p); err == nil {
			speaker.scriptPath = p
			break
		}
	}

	return speaker
}

func getBlabberRoot() string {
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(filepath.Dir(exe))
		if _, err := os.Stat(filepath.Join(dir, "scripts", "sherpa-tts.py")); err == nil {
			return dir
		}
	}

	commonPaths := []string{
		filepath.Join(os.Getenv("HOME"), "blabber"),
		filepath.Join(os.Getenv("HOME"), ".local", "share", "blabber"),
		"/opt/homebrew/share/blabber",
	}

	for _, p := range commonPaths {
		if _, err := os.Stat(filepath.Join(p, "scripts", "sherpa-tts.py")); err == nil {
			return p
		}
	}

	return ""
}

func (s *SherpaSpeaker) Name() string {
	return "sherpa-onnx (python)"
}

func (s *SherpaSpeaker) Available() bool {
	if s.scriptPath == "" {
		return false
	}

	// Check if sherpa_onnx Python module is installed
	cmd := exec.Command("python3", "-c", "import sherpa_onnx")
	if err := cmd.Run(); err != nil {
		return false
	}

	// Check if Kokoro model exists (prefer multi-lang)
	modelDirs := []string{
		filepath.Join(os.Getenv("HOME"), ".local", "share", "kokoro", "kokoro-multi-lang-v1_0"),
		filepath.Join(os.Getenv("HOME"), ".local", "share", "kokoro", "kokoro-multi-lang-v1_1"),
		filepath.Join(os.Getenv("HOME"), ".local", "share", "kokoro", "kokoro-en-v0_19"),
		filepath.Join(os.Getenv("HOME"), ".local", "share", "sherpa-onnx", "kokoro-multi-lang-v1_0"),
	}

	for _, dir := range modelDirs {
		if _, err := os.Stat(filepath.Join(dir, "model.onnx")); err == nil {
			return true
		}
	}

	return false
}

func (s *SherpaSpeaker) Speak(message string) (<-chan struct{}, error) {
	done := make(chan struct{})
	if !s.cfg.Enabled || message == "" {
		close(done)
		return done, nil
	}

	if !s.Available() {
		return nil, fmt.Errorf("sherpa-onnx not available")
	}

	args := []string{s.scriptPath}

	if s.cfg.Speed > 0 {
		args = append(args, "-s", fmt.Sprintf("%.2f", s.cfg.Speed))
	}

	args = append(args, message)

	cmd := exec.Command("python3", args...)

	// Run non-blocking
	go func() {
		cmd.Run()
		close(done)
	}()

	return done, nil
}

func (s *SherpaSpeaker) Close() {}
func (s *SherpaSpeaker) Stop()  {}

// MacSpeaker uses macOS built-in say command
type MacSpeaker struct {
	cfg Config
}

func (s *MacSpeaker) Name() string {
	return "say"
}

func (s *MacSpeaker) Available() bool {
	_, err := exec.LookPath("say")
	return err == nil
}

func (s *MacSpeaker) Close() {}
func (s *MacSpeaker) Stop()  { exec.Command("killall", "say").Run() }

func (s *MacSpeaker) Speak(message string) (<-chan struct{}, error) {
	done := make(chan struct{})
	if !s.cfg.Enabled || message == "" {
		close(done)
		return done, nil
	}

	rate := int(175 * s.cfg.Speed)
	if rate <= 0 {
		rate = 200
	}

	cmd := exec.Command("say", "-v", "Samantha", "-r", fmt.Sprintf("%d", rate), message)
	go func() {
		cmd.Run()
		close(done)
	}()
	return done, nil
}

// IsSetup returns true if native Kokoro or Python Kokoro is available
func IsSetup() bool {
	// Check for Kokoro model (prefer multi-lang)
	modelDirs := []string{
		filepath.Join(os.Getenv("HOME"), ".local", "share", "kokoro", "kokoro-multi-lang-v1_0"),
		filepath.Join(os.Getenv("HOME"), ".local", "share", "kokoro", "kokoro-multi-lang-v1_1"),
		filepath.Join(os.Getenv("HOME"), ".local", "share", "kokoro", "kokoro-en-v0_19"),
		filepath.Join(os.Getenv("HOME"), ".local", "share", "sherpa-onnx", "kokoro-multi-lang-v1_0"),
	}

	for _, dir := range modelDirs {
		if _, err := os.Stat(filepath.Join(dir, "model.onnx")); err == nil {
			return true
		}
	}

	return false
}
