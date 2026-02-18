//go:build linux

package tts

import (
	"fmt"
	"os/exec"
)

// EspeakSpeaker uses espeak-ng for TTS on Linux
type EspeakSpeaker struct {
	cfg    Config
	tool   string // "espeak-ng" or "spd-say"
	cmdPid *exec.Cmd
}

func newEspeakSpeaker(cfg Config) *EspeakSpeaker {
	s := &EspeakSpeaker{cfg: cfg}
	if path, err := exec.LookPath("espeak-ng"); err == nil {
		s.tool = path
	} else if path, err := exec.LookPath("spd-say"); err == nil {
		s.tool = path
	}
	return s
}

func (s *EspeakSpeaker) Name() string {
	return "espeak-ng"
}

func (s *EspeakSpeaker) Available() bool {
	return s.tool != ""
}

func (s *EspeakSpeaker) Close() {}

func (s *EspeakSpeaker) Stop() {
	if s.cmdPid != nil && s.cmdPid.Process != nil {
		s.cmdPid.Process.Kill()
		s.cmdPid = nil
	}
}

func (s *EspeakSpeaker) Speak(message string) (<-chan struct{}, error) {
	done := make(chan struct{})
	if !s.cfg.Enabled || message == "" {
		close(done)
		return done, nil
	}

	if !s.Available() {
		return nil, fmt.Errorf("espeak-ng/spd-say not available")
	}

	var cmd *exec.Cmd
	if s.tool == "spd-say" {
		rate := "0"
		if s.cfg.Speed > 0 && s.cfg.Speed != 1.0 {
			// spd-say rate is percentage change: -100 to 100
			rate = fmt.Sprintf("%d", int((s.cfg.Speed-1.0)*100))
		}
		cmd = exec.Command(s.tool, "-r", rate, "-w", message)
	} else {
		// espeak-ng
		speed := "175"
		if s.cfg.Speed > 0 {
			speed = fmt.Sprintf("%d", int(175*s.cfg.Speed))
		}
		cmd = exec.Command(s.tool, "-s", speed, message)
	}

	s.cmdPid = cmd
	go func() {
		cmd.Run()
		close(done)
	}()
	return done, nil
}

// NewPlatformFallbackSpeaker returns the platform-specific fallback TTS speaker.
func NewPlatformFallbackSpeaker(cfg Config) Speaker {
	return newEspeakSpeaker(cfg)
}
