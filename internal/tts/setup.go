package tts

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Setup downloads and installs the Kokoro TTS and Whisper STT models
// Note: With native Go bindings, no Python required
func Setup() error {
	fmt.Println("=== Blabber Setup ===")
	fmt.Println()

	// Setup Kokoro TTS
	if err := setupKokoro(); err != nil {
		return err
	}

	// Setup Whisper STT
	if err := setupWhisper(); err != nil {
		return err
	}

	fmt.Println()
	fmt.Println("✓ Setup complete!")
	fmt.Println()
	fmt.Println("You can now run: blabberd")
	fmt.Println()
	fmt.Println("Features:")
	fmt.Println("  - Kokoro TTS: High-quality neural text-to-speech")
	fmt.Println("  - Whisper STT: Voice input via triple Cmd+C")
	fmt.Println()

	return nil
}

func setupKokoro() error {
	// Use the newer multi-lang model which has proper espeak-ng-data
	modelDir := filepath.Join(os.Getenv("HOME"), ".local", "share", "kokoro", "kokoro-multi-lang-v1_0")
	modelFile := filepath.Join(modelDir, "model.onnx")

	if _, err := os.Stat(modelFile); err == nil {
		fmt.Println("✓ Kokoro TTS model already installed")
		return nil
	}

	// Check for old model and suggest removal
	oldModelDir := filepath.Join(os.Getenv("HOME"), ".local", "share", "kokoro", "kokoro-en-v0_19")
	if _, err := os.Stat(oldModelDir); err == nil {
		fmt.Println("Note: Removing old kokoro-en-v0_19 model (has espeak-ng issues)")
		os.RemoveAll(oldModelDir)
	}

	fmt.Println("Downloading Kokoro TTS model (~350MB)...")

	kokoroDir := filepath.Join(os.Getenv("HOME"), ".local", "share", "kokoro")
	if err := os.MkdirAll(kokoroDir, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %v", err)
	}

	tarFile := filepath.Join(kokoroDir, "kokoro-multi-lang-v1_0.tar.bz2")
	downloadURL := "https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/kokoro-multi-lang-v1_0.tar.bz2"

	curlCmd := exec.Command("curl", "-L", "--progress-bar", "-o", tarFile, downloadURL)
	curlCmd.Stdout = os.Stdout
	curlCmd.Stderr = os.Stderr
	if err := curlCmd.Run(); err != nil {
		return fmt.Errorf("failed to download Kokoro model: %v", err)
	}

	fmt.Println("Extracting...")
	tarCmd := exec.Command("tar", "xjf", tarFile, "-C", kokoroDir)
	if err := tarCmd.Run(); err != nil {
		return fmt.Errorf("failed to extract Kokoro model: %v", err)
	}

	os.Remove(tarFile)

	if _, err := os.Stat(modelFile); err != nil {
		return fmt.Errorf("Kokoro model extraction failed: %v", err)
	}

	fmt.Println("✓ Kokoro TTS model installed (multi-lang v1.0 with 53 voices)")
	return nil
}

func setupWhisper() error {
	modelDir := filepath.Join(os.Getenv("HOME"), ".local", "share", "whisper", "whisper-tiny.en")
	encoderFile := filepath.Join(modelDir, "tiny.en-encoder.onnx")

	if _, err := os.Stat(encoderFile); err == nil {
		fmt.Println("✓ Whisper STT model already installed")
		return nil
	}

	fmt.Println()
	fmt.Println("Downloading Whisper STT model (~40MB)...")

	whisperDir := filepath.Join(os.Getenv("HOME"), ".local", "share", "whisper")
	if err := os.MkdirAll(whisperDir, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %v", err)
	}

	tarFile := filepath.Join(whisperDir, "whisper-tiny.en.tar.bz2")
	downloadURL := "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-whisper-tiny.en.tar.bz2"

	curlCmd := exec.Command("curl", "-L", "--progress-bar", "-o", tarFile, downloadURL)
	curlCmd.Stdout = os.Stdout
	curlCmd.Stderr = os.Stderr
	if err := curlCmd.Run(); err != nil {
		return fmt.Errorf("failed to download Whisper model: %v", err)
	}

	fmt.Println("Extracting...")
	tarCmd := exec.Command("tar", "xjf", tarFile, "-C", whisperDir)
	if err := tarCmd.Run(); err != nil {
		return fmt.Errorf("failed to extract Whisper model: %v", err)
	}

	// The archive extracts to sherpa-onnx-whisper-tiny.en, rename to whisper-tiny.en
	extractedDir := filepath.Join(whisperDir, "sherpa-onnx-whisper-tiny.en")
	if _, err := os.Stat(extractedDir); err == nil {
		os.Rename(extractedDir, modelDir)
	}

	os.Remove(tarFile)

	// Check for actual model file (with tiny.en- prefix)
	if _, err := os.Stat(encoderFile); err != nil {
		return fmt.Errorf("Whisper model extraction failed: %v", err)
	}

	fmt.Println("✓ Whisper STT model installed")
	return nil
}

// Uninstall removes the Kokoro model
func Uninstall() error {
	kokoroDir := filepath.Join(os.Getenv("HOME"), ".local", "share", "kokoro")
	
	if _, err := os.Stat(kokoroDir); os.IsNotExist(err) {
		fmt.Println("Nothing to uninstall - Kokoro model not found.")
		return nil
	}

	fmt.Println("Removing Kokoro TTS model...")
	if err := os.RemoveAll(kokoroDir); err != nil {
		return fmt.Errorf("failed to remove model: %v", err)
	}

	fmt.Println("✓ Kokoro model removed.")
	return nil
}
