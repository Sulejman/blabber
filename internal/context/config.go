package context

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// BlabberConfig represents the .blabber.json project configuration file
type BlabberConfig struct {
	Language       string               `json:"language,omitempty"`
	Framework      string               `json:"framework,omitempty"`
	Description    string               `json:"description,omitempty"`
	Goals          []string             `json:"goals,omitempty"`
	IgnorePatterns []string             `json:"ignore_patterns,omitempty"`
	Databases      []DatabaseConfig     `json:"databases,omitempty"`
	Voice          *VoiceSettings       `json:"voice,omitempty"`
	Intelligence   *IntelligenceSettings `json:"intelligence,omitempty"`
}

// IntelligenceSettings holds LLM model configuration
type IntelligenceSettings struct {
	Model      string `json:"model,omitempty"`       // Default model for all tasks
	QuickModel string `json:"quick_model,omitempty"` // Fast tasks: file changes, startup
	DeepModel  string `json:"deep_model,omitempty"`  // Complex tasks: voice, clipboard, image
}

// DatabaseConfig holds database connection settings
type DatabaseConfig struct {
	Name     string `json:"name"`
	Driver   string `json:"driver"` // "sqlite", "postgres", "mongodb"
	DSN      string `json:"dsn"`
	ReadOnly bool   `json:"readonly"`
}

// VoiceSettings holds voice-related configuration
type VoiceSettings struct {
	Voice string  `json:"voice,omitempty"` // Voice name
	Speed float64 `json:"speed,omitempty"` // Speed multiplier
}

// LoadProjectConfig loads .blabber.json from the given directory.
// Returns nil if the file doesn't exist.
func LoadProjectConfig(dir string) *BlabberConfig {
	path := filepath.Join(dir, ".blabber.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	var cfg BlabberConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil
	}

	return &cfg
}

// LoadUserConfig loads global config from ~/.config/blabber/config.json
func LoadUserConfig() *BlabberConfig {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}

	path := filepath.Join(home, ".config", "blabber", "config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	var cfg BlabberConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil
	}

	return &cfg
}
