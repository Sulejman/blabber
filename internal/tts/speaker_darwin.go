//go:build darwin

package tts

import (
	"fmt"
	"os/exec"
)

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

// NewPlatformFallbackSpeaker returns the platform-specific fallback TTS speaker.
func NewPlatformFallbackSpeaker(cfg Config) Speaker {
	return &MacSpeaker{cfg: cfg}
}
