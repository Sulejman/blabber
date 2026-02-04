package voice

import (
	"fmt"
	"sync"
	"time"
)


// Input handles voice input (recording + transcription)
type Input struct {
	recorder         *Recorder
	recognizer       *Recognizer
	mu               sync.Mutex
	listening        bool
	silenceThreshold float32    // Calibrated silence threshold
	onResult         func(string) // Callback when transcription is ready
	onStart          func()       // Callback when listening starts
	onStop           func()       // Callback when listening stops
	onAudioLevel     func(float32) // Callback for real-time audio level
}

// NewInput creates a new voice input handler
func NewInput() (*Input, error) {
	recorder, err := NewRecorder(30) // Max 30 seconds
	if err != nil {
		return nil, fmt.Errorf("failed to create recorder: %v", err)
	}

	recognizer, err := NewRecognizer()
	if err != nil {
		recorder.Close()
		return nil, fmt.Errorf("failed to create recognizer: %v", err)
	}

	input := &Input{
		recorder:         recorder,
		recognizer:       recognizer,
		silenceThreshold: 0.02, // default, will be calibrated below
	}

	// Calibrate noise floor (500ms ambient recording)
	threshold := recorder.CalibrateNoiseFloor(500 * time.Millisecond)
	input.silenceThreshold = threshold

	// Set up audio level callback for real-time VU meter
	recorder.SetChunkCallback(func(chunk []float32) {
		input.mu.Lock()
		cb := input.onAudioLevel
		input.mu.Unlock()
		if cb != nil {
			cb(ComputeRMS(chunk))
		}
	})

	return input, nil
}

// SetCallbacks sets the event callbacks
func (v *Input) SetCallbacks(onStart, onStop func(), onResult func(string)) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.onStart = onStart
	v.onStop = onStop
	v.onResult = onResult
}

// SetAudioLevelCallback sets a callback for real-time audio level updates (VU meter)
func (v *Input) SetAudioLevelCallback(cb func(float32)) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.onAudioLevel = cb
}

// StartListening begins recording audio
func (v *Input) StartListening() error {
	v.mu.Lock()
	if v.listening {
		v.mu.Unlock()
		return nil
	}
	v.listening = true
	onStart := v.onStart
	v.mu.Unlock()

	if onStart != nil {
		onStart()
	}

	return v.recorder.Start()
}

// StopListening stops recording and transcribes the audio
func (v *Input) StopListening() (string, error) {
	v.mu.Lock()
	if !v.listening {
		v.mu.Unlock()
		return "", nil
	}
	v.listening = false
	onStop := v.onStop
	onResult := v.onResult
	v.mu.Unlock()

	samples := v.recorder.Stop()

	if onStop != nil {
		onStop()
	}

	if len(samples) < 1600 { // Less than 0.1 second
		return "", nil
	}

	if v.recognizer == nil {
		return "", fmt.Errorf("recognizer not available")
	}

	text, err := v.recognizer.Transcribe(samples)
	if err != nil {
		return "", err
	}

	if onResult != nil && text != "" {
		onResult(text)
	}

	return text, nil
}

// ListenAndTranscribe records until silence and returns transcription
func (v *Input) ListenAndTranscribe() (string, error) {
	v.mu.Lock()
	if v.listening {
		v.mu.Unlock()
		return "", fmt.Errorf("already listening")
	}
	v.listening = true
	onStart := v.onStart
	onStop := v.onStop
	onResult := v.onResult
	v.mu.Unlock()

	if onStart != nil {
		onStart()
	}

	// Record until 2 seconds of silence or 30 seconds max
	// Wait at least 2 seconds before checking for silence
	samples, err := v.recorder.RecordUntilSilenceWithMinDuration(
		30*time.Second,        // Max duration
		2*time.Second,         // Min duration before silence detection
		v.silenceThreshold,    // Calibrated silence threshold
		2*time.Second,         // Silence duration to stop
	)

	v.mu.Lock()
	v.listening = false
	v.mu.Unlock()

	if onStop != nil {
		onStop()
	}

	if err != nil {
		return "", err
	}

	if len(samples) < 1600 { // Less than 0.1 second
		return "", nil
	}

	if v.recognizer == nil {
		return "", fmt.Errorf("recognizer not available")
	}

	text, err := v.recognizer.Transcribe(samples)
	if err != nil {
		return "", err
	}

	if onResult != nil && text != "" {
		onResult(text)
	}

	return text, nil
}

// IsListening returns true if currently recording
func (v *Input) IsListening() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.listening
}

// Available returns true if voice input is available
func (v *Input) Available() bool {
	return v.recognizer != nil && v.recognizer.Available()
}

// Close releases all resources
func (v *Input) Close() {
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.recorder != nil {
		v.recorder.Close()
		v.recorder = nil
	}
	if v.recognizer != nil {
		v.recognizer.Close()
		v.recognizer = nil
	}
}
