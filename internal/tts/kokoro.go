// Package tts provides text-to-speech using sherpa-onnx with Kokoro model.
package tts

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"github.com/sulejman/blabber/internal/audio"

	sherpa "github.com/sulejman/blabber/internal/sherpabridge"
)

const (
	kokoroSampleRate = 24000
	kokoroChannels   = 1
)

// KokoroSpeaker uses sherpa-onnx with Kokoro model for high-quality local TTS
type KokoroSpeaker struct {
	cfg         Config
	tts         *sherpa.OfflineTts
	player      *audio.Player
	modelDir    string
	voiceID     int // Kokoro voice ID (0-based)
	mu          sync.Mutex
	genMu       sync.Mutex // Protects TTS generation (CGO not thread-safe)
	initialized bool
	stopChan    chan struct{} // Signal to stop current playback
	doneChan    chan struct{} // Closed when playback goroutine exits
	debugLog    func(string, ...any)
}

// sentence splitting regex - splits on .!? followed by whitespace
var sentenceRe = regexp.MustCompile(`[.!?]+\s+`)

// trailingPunctRe strips trailing sentence punctuation from segments
var trailingPunctRe = regexp.MustCompile(`[.!?]+$`)

// abbreviations maps common abbreviations to prevent splitting on their dots
var abbreviations = map[string]bool{
	"Dr.": true, "Mr.": true, "Mrs.": true, "Ms.": true, "Prof.": true,
	"Inc.": true, "Ltd.": true, "vs.": true, "etc.": true,
	"i.e.": true, "e.g.": true, "U.S.": true, "U.K.": true,
	"St.": true, "Jr.": true, "Sr.": true, "Ph.D.": true,
	"Ave.": true, "Blvd.": true, "Dept.": true, "Est.": true,
}

// initChdirMu protects the os.Chdir calls during TTS initialization,
// since Chdir is process-global and affects all goroutines.
var initChdirMu sync.Mutex

// trimSpaceRe matches leading/trailing whitespace for sentence cleanup
var trimSpaceRe = regexp.MustCompile(`^\s+|\s+$`)

// Kokoro voice IDs (multi-lang model)
const (
	VoiceAfAlloy  = 0  // American female
	VoiceAfHeart  = 3  // American female
	VoiceAmAdam   = 11 // American male
	VoiceBfEmma   = 21 // British female
	VoiceBmGeorge = 26 // British male (default)
)

// NewKokoroSpeaker creates a new Kokoro TTS speaker
func NewKokoroSpeaker(cfg Config) *KokoroSpeaker {
	ks := &KokoroSpeaker{
		cfg:      cfg,
		voiceID:  VoiceBmGeorge, // British male - George (default)
		debugLog: func(string, ...any) {}, // no-op by default
	}

	// Apply voice config from ~/.config/blabber/voice.json if present
	if voiceCfg := LoadVoiceConfig(); voiceCfg != nil {
		if id := voiceCfg.VoiceID(); id >= 0 {
			ks.voiceID = id
		}
		if voiceCfg.Speed > 0 {
			ks.cfg.Speed = voiceCfg.Speed
		}
	}

	// Find model directory
	ks.modelDir = findKokoroModelDir()
	if ks.modelDir == "" {
		return ks // Not available
	}

	// Initialize TTS engine at startup (before other CGO components)
	if err := ks.initTTS(); err != nil {
		fmt.Fprintf(os.Stderr, "Kokoro TTS init failed: %v\n", err)
		return ks
	}

	// Initialize audio player
	player, err := audio.NewPlayer(kokoroSampleRate, kokoroChannels)
	if err != nil {
		return ks
	}
	ks.player = player
	ks.initialized = true

	return ks
}


func (ks *KokoroSpeaker) initTTS() error {
	// Prefer bundled espeak-ng-data from model (more reliable, tested with model)
	espeakDir := filepath.Join(ks.modelDir, "espeak-ng-data")
	if _, err := os.Stat(filepath.Join(espeakDir, "phontab")); err != nil {
		// Fall back to system espeak-ng-data
		espeakDir = findEspeakDataDir()
		if espeakDir == "" {
			hint := "brew install espeak-ng"
		if runtime.GOOS == "linux" {
			hint = "sudo apt install espeak-ng"
		}
		return fmt.Errorf("espeak-ng-data not found - install with: %s", hint)
		}
	}

	kokoroConfig := sherpa.OfflineTtsKokoroModelConfig{
		Model:       filepath.Join(ks.modelDir, "model.onnx"),
		Voices:      filepath.Join(ks.modelDir, "voices.bin"),
		Tokens:      filepath.Join(ks.modelDir, "tokens.txt"),
		DataDir:     espeakDir,
		LengthScale: 1.0,
	}

	// For multi-lang models, set lexicon (required for kokoro >= v1.0)
	// Use British English lexicon for British voices
	lexiconPath := filepath.Join(ks.modelDir, "lexicon-gb-en.txt")
	if _, err := os.Stat(lexiconPath); err != nil {
		lexiconPath = filepath.Join(ks.modelDir, "lexicon-us-en.txt")
	}
	if _, err := os.Stat(lexiconPath); err == nil {
		kokoroConfig.Lexicon = lexiconPath
		dictDir := filepath.Join(ks.modelDir, "dict")
		if _, err := os.Stat(dictDir); err == nil {
			kokoroConfig.DictDir = dictDir
		}
	}

	config := &sherpa.OfflineTtsConfig{
		Model: sherpa.OfflineTtsModelConfig{
			Kokoro:     kokoroConfig,
			NumThreads: 4,
			Debug:      0,
			Provider:   "cpu",
		},
		MaxNumSentences: 1, // Process one sentence at a time for streaming
	}

	// Temporarily change to model directory during TTS creation to avoid espeak-ng
	// working directory issues (some directories cause phoneme table failures).
	// Protected by initChdirMu since os.Chdir is process-global.
	initChdirMu.Lock()
	origDir, _ := os.Getwd()
	os.Chdir(ks.modelDir)
	ks.tts = sherpa.NewOfflineTts(config)
	os.Chdir(origDir)
	initChdirMu.Unlock()

	if ks.tts == nil {
		return fmt.Errorf("failed to create TTS engine")
	}

	return nil
}

// findEspeakDataDir finds the espeak-ng-data directory
// Note: We avoid running `espeak-ng --version` as it may initialize the library
// with system settings that conflict with sherpa-onnx's bundled data
func findEspeakDataDir() string {
	possibleDirs := []string{
		"/opt/homebrew/Cellar/espeak-ng/1.52.0/share/espeak-ng-data",
		"/opt/homebrew/share/espeak-ng-data",
		"/usr/local/share/espeak-ng-data",
		"/usr/share/espeak-ng-data",
	}

	for _, dir := range possibleDirs {
		if _, err := os.Stat(filepath.Join(dir, "phontab")); err == nil {
			return dir
		}
	}

	return ""
}

func findKokoroModelDir() string {
	// Prefer multi-lang model (more voices, British English support)
	possibleDirs := []string{
		filepath.Join(os.Getenv("HOME"), ".local", "share", "kokoro", "kokoro-multi-lang-v1_0"),
		filepath.Join(os.Getenv("HOME"), ".local", "share", "kokoro", "kokoro-multi-lang-v1_1"),
		filepath.Join(os.Getenv("HOME"), ".local", "share", "sherpa-onnx", "kokoro-multi-lang-v1_0"),
		"/opt/homebrew/share/sherpa-onnx/kokoro-multi-lang-v1_0",
		"/usr/local/share/sherpa-onnx/kokoro-multi-lang-v1_0",
		// Fall back to English-only model
		filepath.Join(os.Getenv("HOME"), ".local", "share", "kokoro", "kokoro-en-v0_19"),
		filepath.Join(os.Getenv("HOME"), ".local", "share", "sherpa-onnx", "kokoro-en-v0_19"),
	}

	for _, dir := range possibleDirs {
		modelPath := filepath.Join(dir, "model.onnx")
		if _, err := os.Stat(modelPath); err == nil {
			return dir
		}
	}

	return ""
}

func (ks *KokoroSpeaker) Name() string {
	return "kokoro (native)"
}

// Available returns true if TTS is ready
func (ks *KokoroSpeaker) Available() bool {
	return ks.initialized && ks.tts != nil && ks.player != nil
}

// splitSentences splits text into sentences for streaming.
// Handles abbreviations (Dr., e.g., etc.) to avoid false splits.
func splitSentences(text string) []string {
	const placeholder = "\x00"
	modified := text

	// Replace abbreviation dots with placeholder to prevent splitting
	for abbr := range abbreviations {
		if strings.Contains(modified, abbr) {
			safe := strings.ReplaceAll(abbr, ".", placeholder)
			modified = strings.ReplaceAll(modified, abbr, safe)
		}
	}

	// Split on sentence boundaries
	parts := sentenceRe.Split(modified, -1)

	// Filter empty strings, trim, restore placeholders, strip trailing punctuation
	var sentences []string
	for _, p := range parts {
		p = trimSpaceRe.ReplaceAllString(p, "")
		p = strings.ReplaceAll(p, placeholder, ".")
		p = trailingPunctRe.ReplaceAllString(p, "")
		if p != "" {
			sentences = append(sentences, p)
		}
	}

	// If no sentences found, return original text trimmed
	if len(sentences) == 0 && strings.TrimSpace(text) != "" {
		return []string{strings.TrimSpace(text)}
	}

	return sentences
}

// Stop stops any currently playing speech and waits for playback to finish
func (ks *KokoroSpeaker) Stop() {
	ks.mu.Lock()
	stopCh := ks.stopChan
	doneCh := ks.doneChan
	if stopCh != nil {
		close(stopCh)
		ks.stopChan = nil
	}
	ks.mu.Unlock()

	// Wait for the playback goroutine to fully exit
	if doneCh != nil {
		<-doneCh
	}
}

// Speak generates and plays speech asynchronously (non-blocking).
// Returns a channel that is closed when playback completes (or is stopped).
// Audio starts playing as soon as first sentence is generated.
func (ks *KokoroSpeaker) Speak(message string) (<-chan struct{}, error) {
	if !ks.cfg.Enabled || message == "" {
		ch := make(chan struct{})
		close(ch)
		return ch, nil
	}

	if !ks.Available() {
		return nil, fmt.Errorf("kokoro TTS not available")
	}

	// Stop any current playback (waits for previous goroutine to exit)
	ks.Stop()

	speed := float32(ks.cfg.Speed)
	if speed <= 0 {
		speed = 1.0
	}

	// Split into sentences for streaming effect
	sentences := splitSentences(message)
	ks.debugLog("TTS: %d sentences to speak", len(sentences))
	for i, s := range sentences {
		ks.debugLog("TTS: [%d] %q", i+1, s)
	}

	if len(sentences) == 0 {
		ch := make(chan struct{})
		close(ch)
		return ch, nil
	}

	// Create stop and done channels for this playback
	ks.mu.Lock()
	ks.stopChan = make(chan struct{})
	ks.doneChan = make(chan struct{})
	stopCh := ks.stopChan
	doneCh := ks.doneChan
	ks.mu.Unlock()

	// Run generation and playback in background (non-blocking)
	go func() {
		defer close(doneCh)

		// Channel for audio chunks
		audioChan := make(chan []float32, 2) // Buffer 2 sentences ahead
		playbackDone := make(chan struct{})

		// Playback goroutine - plays audio as it arrives
		go func() {
			sp := ks.player.NewStreamingPlayer()
			for samples := range audioChan {
				ks.debugLog("TTS: playing %d samples", len(samples))
				sp.WriteSamples(samples)
			}
			ks.debugLog("TTS: closing player, waiting for playback to finish")
			sp.Close()
			close(playbackDone)
		}()

		// Generate sentences and send to playback
		// First sentence starts playing immediately while rest generate
		for i, sentence := range sentences {
			// Check if we should stop
			select {
			case <-stopCh:
				ks.debugLog("TTS: stopped at sentence %d", i+1)
				close(audioChan)
				<-playbackDone
				return
			default:
			}

			ks.debugLog("TTS: generating sentence %d: %q", i+1, sentence)
			ks.genMu.Lock()
			audio := ks.tts.Generate(sentence, ks.voiceID, speed)
			ks.genMu.Unlock()
			if audio != nil && len(audio.Samples) > 0 {
				ks.debugLog("TTS: generated %d samples for sentence %d", len(audio.Samples), i+1)
				select {
				case <-stopCh:
					ks.debugLog("TTS: stopped after generating sentence %d", i+1)
					close(audioChan)
					<-playbackDone
					return
				case audioChan <- audio.Samples:
				}
			} else {
				ks.debugLog("TTS: no audio generated for sentence %d", i+1)
			}
		}
		ks.debugLog("TTS: all sentences generated, closing audio channel")
		close(audioChan)

		// Wait for playback to complete
		<-playbackDone
		ks.debugLog("TTS: playback complete")
	}()

	return doneCh, nil
}


// Close releases resources
func (ks *KokoroSpeaker) Close() {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	if ks.tts != nil {
		sherpa.DeleteOfflineTts(ks.tts)
		ks.tts = nil
	}
	if ks.player != nil {
		ks.player.Close()
		ks.player = nil
	}
	ks.initialized = false
}

// SetVoice sets the Kokoro voice ID
func (ks *KokoroSpeaker) SetVoice(voiceID int) {
	ks.voiceID = voiceID
}

// SetDebugLog enables debug logging
func (ks *KokoroSpeaker) SetDebugLog(fn func(string, ...any)) {
	ks.debugLog = fn
}
