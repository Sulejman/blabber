// Package audio provides streaming audio playback using oto.
package audio

import (
	"encoding/binary"
	"io"
	"sync"
	"time"

	"github.com/ebitengine/oto/v3"
)

// Player handles streaming audio playback
type Player struct {
	ctx        *oto.Context
	sampleRate int
	channels   int
	mu         sync.Mutex
}

// NewPlayer creates a new audio player
// sampleRate: typically 24000 for Kokoro
// channels: 1 for mono, 2 for stereo
func NewPlayer(sampleRate, channels int) (*Player, error) {
	op := &oto.NewContextOptions{
		SampleRate:   sampleRate,
		ChannelCount: channels,
		Format:       oto.FormatSignedInt16LE,
	}

	ctx, ready, err := oto.NewContext(op)
	if err != nil {
		return nil, err
	}
	<-ready

	return &Player{
		ctx:        ctx,
		sampleRate: sampleRate,
		channels:   channels,
	}, nil
}

// StreamingPlayer allows writing audio chunks as they're generated
type StreamingPlayer struct {
	player    *oto.Player
	pipeRead  *io.PipeReader
	pipeWrite *io.PipeWriter
	done      chan struct{}
	stopped   bool
	mu        sync.Mutex
}

// NewStreamingPlayer creates a player that starts playing immediately
// as audio data is written to it
func (p *Player) NewStreamingPlayer() *StreamingPlayer {
	pr, pw := io.Pipe()

	sp := &StreamingPlayer{
		player:    p.ctx.NewPlayer(pr),
		pipeRead:  pr,
		pipeWrite: pw,
		done:      make(chan struct{}),
	}

	// Start playback in background - it will play audio as it arrives
	go func() {
		sp.player.Play()
		// Wait for playback to complete
		for sp.player.IsPlaying() {
			time.Sleep(10 * time.Millisecond) // Avoid busy loop
		}
		close(sp.done)
	}()

	return sp
}

// WriteSamples writes float32 samples to the player
// Converts float32 [-1.0, 1.0] to int16 PCM
func (sp *StreamingPlayer) WriteSamples(samples []float32) error {
	sp.mu.Lock()
	defer sp.mu.Unlock()

	// Convert float32 to int16 PCM
	pcm := make([]byte, len(samples)*2)
	for i, s := range samples {
		// Clamp to [-1, 1]
		if s > 1.0 {
			s = 1.0
		} else if s < -1.0 {
			s = -1.0
		}
		// Convert to int16
		val := int16(s * 32767)
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(val))
	}

	_, err := sp.pipeWrite.Write(pcm)
	return err
}

// Close signals end of audio and waits for playback to finish
func (sp *StreamingPlayer) Close() {
	sp.pipeWrite.Close()
	<-sp.done
	sp.player.Close()
}

// Close releases the audio context
func (p *Player) Close() error {
	return nil // oto.Context doesn't need explicit closing
}

// PlaySamples plays audio samples directly (non-streaming, blocking)
func (p *Player) PlaySamples(samples []float32) {
	sp := p.NewStreamingPlayer()
	sp.WriteSamples(samples)
	sp.Close()
}
