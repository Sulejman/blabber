//go:build linux

// Package sherpabridge provides platform-specific imports for sherpa-onnx.
// On macOS it re-exports from sherpa-onnx-go-macos, on Linux from sherpa-onnx-go-linux.
package sherpabridge

import linux "github.com/k2-fsa/sherpa-onnx-go-linux"

// TTS types
type OfflineTts = linux.OfflineTts
type OfflineTtsConfig = linux.OfflineTtsConfig
type OfflineTtsModelConfig = linux.OfflineTtsModelConfig
type OfflineTtsKokoroModelConfig = linux.OfflineTtsKokoroModelConfig

// STT types
type OfflineRecognizer = linux.OfflineRecognizer
type OfflineRecognizerConfig = linux.OfflineRecognizerConfig
type FeatureConfig = linux.FeatureConfig
type OfflineModelConfig = linux.OfflineModelConfig
type OfflineWhisperModelConfig = linux.OfflineWhisperModelConfig
type OfflineStream = linux.OfflineStream

// TTS functions
var NewOfflineTts = linux.NewOfflineTts
var DeleteOfflineTts = linux.DeleteOfflineTts

// STT functions
var NewOfflineRecognizer = linux.NewOfflineRecognizer
var DeleteOfflineRecognizer = linux.DeleteOfflineRecognizer
var NewOfflineStream = linux.NewOfflineStream
var DeleteOfflineStream = linux.DeleteOfflineStream
