//go:build darwin

// Package sherpabridge provides platform-specific imports for sherpa-onnx.
// On macOS it re-exports from sherpa-onnx-go-macos, on Linux from sherpa-onnx-go-linux.
package sherpabridge

import macos "github.com/k2-fsa/sherpa-onnx-go-macos"

// TTS types
type OfflineTts = macos.OfflineTts
type OfflineTtsConfig = macos.OfflineTtsConfig
type OfflineTtsModelConfig = macos.OfflineTtsModelConfig
type OfflineTtsKokoroModelConfig = macos.OfflineTtsKokoroModelConfig

// STT types
type OfflineRecognizer = macos.OfflineRecognizer
type OfflineRecognizerConfig = macos.OfflineRecognizerConfig
type FeatureConfig = macos.FeatureConfig
type OfflineModelConfig = macos.OfflineModelConfig
type OfflineWhisperModelConfig = macos.OfflineWhisperModelConfig
type OfflineStream = macos.OfflineStream

// TTS functions
var NewOfflineTts = macos.NewOfflineTts
var DeleteOfflineTts = macos.DeleteOfflineTts

// STT functions
var NewOfflineRecognizer = macos.NewOfflineRecognizer
var DeleteOfflineRecognizer = macos.DeleteOfflineRecognizer
var NewOfflineStream = macos.NewOfflineStream
var DeleteOfflineStream = macos.DeleteOfflineStream
