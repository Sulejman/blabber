// Package voice provides voice input using Whisper speech recognition.
package voice

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"sync"
	"time"

	"github.com/gen2brain/malgo"
)

const (
	sampleRate = 16000 // Whisper expects 16kHz
	channels   = 1     // Mono
)

// Recorder captures audio from the microphone
type Recorder struct {
	ctx      *malgo.AllocatedContext
	device   *malgo.Device
	samples  []float32
	mu       sync.Mutex
	running  bool
	maxSecs  int
	onChunk  func([]float32) // Optional callback for each audio chunk
}

// NewRecorder creates a new audio recorder
func NewRecorder(maxSeconds int) (*Recorder, error) {
	ctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to init audio context: %v", err)
	}

	return &Recorder{
		ctx:     ctx,
		maxSecs: maxSeconds,
		samples: make([]float32, 0, sampleRate*maxSeconds),
	}, nil
}

// Start begins recording from the microphone
func (r *Recorder) Start() error {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return nil
	}
	r.samples = r.samples[:0] // Clear previous recording
	r.running = true
	r.mu.Unlock()

	deviceConfig := malgo.DefaultDeviceConfig(malgo.Capture)
	deviceConfig.Capture.Format = malgo.FormatF32
	deviceConfig.Capture.Channels = channels
	deviceConfig.SampleRate = sampleRate
	deviceConfig.Alsa.NoMMap = 1

	// Callback for incoming audio data
	onRecvFrames := func(pSample2, pSample []byte, framecount uint32) {
		r.mu.Lock()
		defer r.mu.Unlock()

		if !r.running {
			return
		}

		// Convert bytes to float32 samples
		reader := bytes.NewReader(pSample)
		for i := uint32(0); i < framecount; i++ {
			var sample float32
			if err := binary.Read(reader, binary.LittleEndian, &sample); err != nil {
				break
			}
			r.samples = append(r.samples, sample)
		}

		// Optional chunk callback
		if r.onChunk != nil {
			chunk := make([]float32, framecount)
			reader.Reset(pSample)
			for i := uint32(0); i < framecount; i++ {
				binary.Read(reader, binary.LittleEndian, &chunk[i])
			}
			r.onChunk(chunk)
		}

		// Stop if we've recorded enough
		if len(r.samples) >= sampleRate*r.maxSecs {
			r.running = false
		}
	}

	deviceCallbacks := malgo.DeviceCallbacks{
		Data: onRecvFrames,
	}

	device, err := malgo.InitDevice(r.ctx.Context, deviceConfig, deviceCallbacks)
	if err != nil {
		return fmt.Errorf("failed to init capture device: %v", err)
	}

	r.device = device

	if err := device.Start(); err != nil {
		return fmt.Errorf("failed to start capture: %v", err)
	}

	return nil
}

// Stop ends the recording and returns the captured samples
func (r *Recorder) Stop() []float32 {
	r.mu.Lock()
	r.running = false
	r.mu.Unlock()

	if r.device != nil {
		r.device.Stop()
		r.device.Uninit()
		r.device = nil
	}

	r.mu.Lock()
	samples := make([]float32, len(r.samples))
	copy(samples, r.samples)
	r.mu.Unlock()

	return samples
}

// RecordFor records for the specified duration
func (r *Recorder) RecordFor(duration time.Duration) ([]float32, error) {
	if err := r.Start(); err != nil {
		return nil, err
	}

	time.Sleep(duration)

	return r.Stop(), nil
}

// RecordUntilSilence records until silence is detected or maxDuration
func (r *Recorder) RecordUntilSilence(maxDuration time.Duration, silenceThreshold float32, silenceDuration time.Duration) ([]float32, error) {
	return r.RecordUntilSilenceWithMinDuration(maxDuration, 0, silenceThreshold, silenceDuration)
}

// RecordUntilSilenceWithMinDuration records until silence is detected, but waits at least minDuration before checking
func (r *Recorder) RecordUntilSilenceWithMinDuration(maxDuration, minDuration time.Duration, silenceThreshold float32, silenceDuration time.Duration) ([]float32, error) {
	if err := r.Start(); err != nil {
		return nil, err
	}

	startTime := time.Now()
	deadline := startTime.Add(maxDuration)
	silenceStart := time.Time{}

	for time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)

		r.mu.Lock()
		if !r.running {
			r.mu.Unlock()
			break
		}

		// Don't check for silence until minDuration has passed
		if time.Since(startTime) < minDuration {
			r.mu.Unlock()
			continue
		}

		// Check recent samples for silence
		if len(r.samples) > int(sampleRate/10) { // Last 100ms
			recent := r.samples[len(r.samples)-int(sampleRate/10):]
			maxAmp := float32(0)
			for _, s := range recent {
				if s < 0 {
					s = -s
				}
				if s > maxAmp {
					maxAmp = s
				}
			}

			if maxAmp < silenceThreshold {
				if silenceStart.IsZero() {
					silenceStart = time.Now()
				} else if time.Since(silenceStart) > silenceDuration {
					r.mu.Unlock()
					break
				}
			} else {
				silenceStart = time.Time{}
			}
		}
		r.mu.Unlock()
	}

	return r.Stop(), nil
}

// IsRecording returns true if currently recording
func (r *Recorder) IsRecording() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

// Close releases resources
func (r *Recorder) Close() {
	if r.device != nil {
		r.device.Uninit()
		r.device = nil
	}
	if r.ctx != nil {
		r.ctx.Uninit()
		r.ctx.Free()
		r.ctx = nil
	}
}

// SetChunkCallback sets a callback for each audio chunk (for real-time processing)
func (r *Recorder) SetChunkCallback(cb func([]float32)) {
	r.mu.Lock()
	r.onChunk = cb
	r.mu.Unlock()
}

// CalibrateNoiseFloor records ambient audio for the given duration and returns
// a silence threshold (2x average amplitude). Returns 0.02 as fallback.
func (r *Recorder) CalibrateNoiseFloor(duration time.Duration) float32 {
	samples, err := r.RecordFor(duration)
	if err != nil || len(samples) == 0 {
		return 0.02 // fallback default
	}

	// Calculate average absolute amplitude
	var sum float32
	for _, s := range samples {
		if s < 0 {
			s = -s
		}
		sum += s
	}
	avg := sum / float32(len(samples))

	// Use 2x average as threshold, with minimum floor
	threshold := avg * 2
	if threshold < 0.005 {
		threshold = 0.005
	}
	if threshold > 0.1 {
		threshold = 0.1 // cap to avoid too-high threshold
	}

	return threshold
}

// ComputeRMS calculates the root-mean-square level of audio samples
func ComputeRMS(samples []float32) float32 {
	if len(samples) == 0 {
		return 0
	}
	var sum float32
	for _, s := range samples {
		sum += s * s
	}
	mean := sum / float32(len(samples))
	if mean <= 0 {
		return 0
	}
	// Newton's method for float32 sqrt
	x := mean
	for i := 0; i < 10; i++ {
		x = (x + mean/x) / 2
	}
	return x
}
