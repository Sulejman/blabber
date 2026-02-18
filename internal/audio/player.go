// Package audio provides streaming audio playback using malgo (miniaudio).
package audio

import (
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/gen2brain/malgo"
)

// Player handles streaming audio playback
type Player struct {
	ctx        *malgo.AllocatedContext
	sampleRate int
	channels   int
}

// NewPlayer creates a new audio player
// sampleRate: typically 24000 for Kokoro
// channels: 1 for mono, 2 for stereo
func NewPlayer(sampleRate, channels int) (*Player, error) {
	ctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		return nil, fmt.Errorf("audio init context: %w", err)
	}

	return &Player{
		ctx:        ctx,
		sampleRate: sampleRate,
		channels:   channels,
	}, nil
}

// StreamingPlayer allows writing audio chunks as they're generated.
// Audio begins playing as soon as WriteSamples is called.
type StreamingPlayer struct {
	device *malgo.Device

	mu       sync.Mutex
	buf      []float32 // circular buffer
	rPos     int       // read cursor (total samples read)
	wPos     int       // write cursor (total samples written)
	closed   bool
	initErr  error
}

// NewStreamingPlayer creates a player that starts playing immediately
// as audio data is written to it
func (p *Player) NewStreamingPlayer() *StreamingPlayer {
	bufSize := p.sampleRate * p.channels * 10 // 10 seconds
	sp := &StreamingPlayer{
		buf: make([]float32, bufSize),
	}

	deviceConfig := malgo.DefaultDeviceConfig(malgo.Playback)
	deviceConfig.Playback.Format = malgo.FormatF32
	deviceConfig.Playback.Channels = uint32(p.channels)
	deviceConfig.SampleRate = uint32(p.sampleRate)
	deviceConfig.Alsa.NoMMap = 1

	onSendFrames := func(pOutputSample, pInputSamples []byte, framecount uint32) {
		samplesNeeded := int(framecount) * p.channels
		bytesNeeded := samplesNeeded * 4 // 4 bytes per float32

		sp.mu.Lock()
		avail := sp.wPos - sp.rPos
		toRead := samplesNeeded
		if toRead > avail {
			toRead = avail
		}

		// Read from circular buffer into output
		for i := 0; i < toRead; i++ {
			idx := (sp.rPos + i) % len(sp.buf)
			sample := sp.buf[idx]
			// Convert float32 to little-endian bytes in place
			bits := math.Float32bits(sample)
			off := i * 4
			pOutputSample[off] = byte(bits)
			pOutputSample[off+1] = byte(bits >> 8)
			pOutputSample[off+2] = byte(bits >> 16)
			pOutputSample[off+3] = byte(bits >> 24)
		}
		sp.rPos += toRead

		// Fill remainder with silence
		for i := toRead * 4; i < bytesNeeded; i++ {
			pOutputSample[i] = 0
		}
		sp.mu.Unlock()
	}

	callbacks := malgo.DeviceCallbacks{
		Data: onSendFrames,
	}

	device, err := malgo.InitDevice(p.ctx.Context, deviceConfig, callbacks)
	if err != nil {
		sp.initErr = fmt.Errorf("audio init playback device: %w", err)
		return sp
	}
	sp.device = device

	if err := device.Start(); err != nil {
		sp.initErr = fmt.Errorf("audio start playback device: %w", err)
		return sp
	}

	return sp
}

// WriteSamples writes float32 samples to the player.
// Samples should be in [-1.0, 1.0] range.
func (sp *StreamingPlayer) WriteSamples(samples []float32) error {
	if sp.initErr != nil {
		return sp.initErr
	}

	sp.mu.Lock()
	defer sp.mu.Unlock()

	for i, s := range samples {
		// Clamp
		if s > 1.0 {
			samples[i] = 1.0
		} else if s < -1.0 {
			samples[i] = -1.0
		}
	}

	for written := 0; written < len(samples); {
		idx := sp.wPos % len(sp.buf)
		n := copy(sp.buf[idx:], samples[written:])
		sp.wPos += n
		written += n
	}

	return nil
}

// Close signals end of audio and waits for playback to finish
func (sp *StreamingPlayer) Close() {
	sp.mu.Lock()
	sp.closed = true
	sp.mu.Unlock()

	// Wait for buffer to drain
	for {
		sp.mu.Lock()
		remaining := sp.wPos - sp.rPos
		sp.mu.Unlock()
		if remaining <= 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Small grace period for the last chunk to reach the speaker
	time.Sleep(50 * time.Millisecond)

	if sp.device != nil {
		sp.device.Stop()
		sp.device.Uninit()
	}
}

// Close releases the audio context
func (p *Player) Close() error {
	if p.ctx != nil {
		p.ctx.Uninit()
		p.ctx.Free()
		p.ctx = nil
	}
	return nil
}

// PlaySamples plays audio samples directly (non-streaming, blocking)
func (p *Player) PlaySamples(samples []float32) {
	sp := p.NewStreamingPlayer()
	sp.WriteSamples(samples)
	sp.Close()
}
