package voice

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	sherpa "github.com/sulejman/blabber/internal/sherpabridge"
)

// Recognizer performs speech-to-text using Whisper
type Recognizer struct {
	recognizer *sherpa.OfflineRecognizer
	modelDir   string
	mu         sync.Mutex
}

// NewRecognizer creates a new Whisper speech recognizer
func NewRecognizer() (*Recognizer, error) {
	modelDir := findWhisperModelDir()
	if modelDir == "" {
		return nil, fmt.Errorf("whisper model not found - run 'blabberd --setup' first")
	}

	config := &sherpa.OfflineRecognizerConfig{
		FeatConfig: sherpa.FeatureConfig{
			SampleRate: 16000,
			FeatureDim: 80,
		},
		ModelConfig: sherpa.OfflineModelConfig{
			Whisper: sherpa.OfflineWhisperModelConfig{
				Encoder:      filepath.Join(modelDir, "tiny.en-encoder.onnx"),
				Decoder:      filepath.Join(modelDir, "tiny.en-decoder.onnx"),
				Language:     "en",
				Task:         "transcribe",
				TailPaddings: -1,
			},
			Tokens:     filepath.Join(modelDir, "tiny.en-tokens.txt"),
			NumThreads: 4,
			Debug:      0,
			Provider:   "cpu",
		},
		DecodingMethod: "greedy_search",
	}

	recognizer := sherpa.NewOfflineRecognizer(config)
	if recognizer == nil {
		return nil, fmt.Errorf("failed to create recognizer")
	}

	return &Recognizer{
		recognizer: recognizer,
		modelDir:   modelDir,
	}, nil
}

func findWhisperModelDir() string {
	// Look for whisper tiny.en model (smallest, English-only, fastest)
	possibleDirs := []string{
		filepath.Join(os.Getenv("HOME"), ".local", "share", "whisper", "whisper-tiny.en"),
		filepath.Join(os.Getenv("HOME"), ".local", "share", "sherpa-onnx", "whisper-tiny.en"),
		filepath.Join(os.Getenv("HOME"), ".local", "share", "blabber", "whisper", "whisper-tiny.en"),
	}

	for _, dir := range possibleDirs {
		encoderPath := filepath.Join(dir, "tiny.en-encoder.onnx")
		if _, err := os.Stat(encoderPath); err == nil {
			return dir
		}
	}

	return ""
}

// Transcribe converts audio samples to text
// samples should be 16kHz mono float32
func (r *Recognizer) Transcribe(samples []float32) (string, error) {
	if len(samples) == 0 {
		return "", nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.recognizer == nil {
		return "", fmt.Errorf("recognizer not initialized")
	}

	stream := sherpa.NewOfflineStream(r.recognizer)
	if stream == nil {
		return "", fmt.Errorf("failed to create stream")
	}
	defer sherpa.DeleteOfflineStream(stream)

	stream.AcceptWaveform(16000, samples)
	r.recognizer.Decode(stream)

	result := stream.GetResult()
	if result == nil {
		return "", nil
	}
	return result.Text, nil
}

// Available returns true if Whisper model is available
func (r *Recognizer) Available() bool {
	return r.recognizer != nil
}

// Close releases resources
func (r *Recognizer) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.recognizer != nil {
		sherpa.DeleteOfflineRecognizer(r.recognizer)
		r.recognizer = nil
	}
}

// IsWhisperSetup returns true if the Whisper model is downloaded
func IsWhisperSetup() bool {
	return findWhisperModelDir() != ""
}
