package tts

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// VoiceConfig holds voice settings from config file
type VoiceConfig struct {
	Voice string  `json:"voice"`   // Voice name (e.g., "BmGeorge", "AfHeart")
	Speed float64 `json:"speed"`   // Speech speed multiplier
}

// voiceNameToID maps human-readable voice names to Kokoro voice IDs
var voiceNameToID = map[string]int{
	"AfAlloy":  VoiceAfAlloy,
	"AfHeart":  VoiceAfHeart,
	"AmAdam":   VoiceAmAdam,
	"BfEmma":   VoiceBfEmma,
	"BmGeorge": VoiceBmGeorge,
}

// LoadVoiceConfig loads voice configuration from ~/.config/blabber/voice.json
func LoadVoiceConfig() *VoiceConfig {
	configPath := filepath.Join(os.Getenv("HOME"), ".config", "blabber", "voice.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil
	}

	var cfg VoiceConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil
	}

	return &cfg
}

// VoiceID returns the Kokoro voice ID for a voice name, or -1 if not found
func (vc *VoiceConfig) VoiceID() int {
	if vc == nil || vc.Voice == "" {
		return -1
	}
	if id, ok := voiceNameToID[vc.Voice]; ok {
		return id
	}
	return -1
}
