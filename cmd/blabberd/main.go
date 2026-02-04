package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"
	"strings"

	projectctx "github.com/sulejman/blabber/internal/context"
	"github.com/sulejman/blabber/internal/daemon"
	"github.com/sulejman/blabber/internal/intelligence"
	"github.com/sulejman/blabber/internal/llm"
	"github.com/sulejman/blabber/internal/tts"
	"github.com/sulejman/blabber/internal/watcher"
)

func main() {
	// Command line flags
	watchDir := flag.String("dir", ".", "Directory to watch")
	settleTime := flag.Int("settle", 2500, "Wait time after last change before analyzing (ms)")
	cooldown := flag.Int("cooldown", 8000, "Minimum time between feedback (ms)")
	mode := flag.String("mode", "balanced", "Feedback mode: errors-only, balanced, chatty")
	goal := flag.String("goal", "", "Set initial session goal(s), comma-separated")
	sessionName := flag.String("session", "", "Session name for history (default: 'default')")
	model := flag.String("model", "", "Default LLM model (haiku, sonnet, opus)")
	quickModel := flag.String("quick-model", "", "Model for fast tasks like file changes (default: haiku)")
	deepModel := flag.String("deep-model", "", "Model for complex tasks like voice/clipboard (default: sonnet)")
	debug := flag.Bool("debug", false, "Enable debug logging")
	setup := flag.Bool("setup", false, "Download and install TTS model")
	flag.Parse()

	// Handle setup
	if *setup {
		if err := tts.Setup(); err != nil {
			log.Fatalf("Setup failed: %v", err)
		}
		return
	}

	// Resolve watch directory
	absWatchDir, err := filepath.Abs(*watchDir)
	if err != nil {
		log.Fatalf("Invalid watch directory: %v", err)
	}

	// Check directory exists
	info, err := os.Stat(absWatchDir)
	if err != nil || !info.IsDir() {
		log.Fatalf("Not a valid directory: %s", absWatchDir)
	}

	// Parse initial goals
	var initialGoals []string
	if *goal != "" {
		for _, g := range strings.Split(*goal, ",") {
			g = strings.TrimSpace(g)
			if g != "" {
				initialGoals = append(initialGoals, g)
			}
		}
	}

	// Build intelligence configuration: defaults → .blabber.json → CLI flags
	intCfg := intelligence.DefaultConfig()
	intCfg.Debug = *debug

	// Merge from .blabber.json if present
	if projCfg := projectctx.LoadProjectConfig(absWatchDir); projCfg != nil && projCfg.Intelligence != nil {
		ic := projCfg.Intelligence
		if ic.Model != "" {
			intCfg.Model = ic.Model
		}
		if ic.QuickModel != "" {
			intCfg.QuickModel = ic.QuickModel
		}
		if ic.DeepModel != "" {
			intCfg.DeepModel = ic.DeepModel
		}
	}

	// CLI flags override everything
	if *model != "" {
		intCfg.Model = *model
	}
	if *quickModel != "" {
		intCfg.QuickModel = *quickModel
	}
	if *deepModel != "" {
		intCfg.DeepModel = *deepModel
	}

	cfg := &daemon.Config{
		SettleTimeMs:       *settleTime,
		CooldownMs:         *cooldown,
		LLMConfig:          llm.DefaultConfig(),
		IntelligenceConfig: &intCfg,
		TTSConfig: tts.Config{
			Enabled: true,
			Speed:   1.2,
		},
		IgnorePatterns:  watcher.DefaultIgnorePatterns(),
		WatchExtensions: watcher.DefaultWatchExtensions(),
		FeedbackMode:    *mode,
		WatchDir:        absWatchDir,
		Debug:           *debug,
		InitialGoals:    initialGoals,
		SessionName:     *sessionName,
	}

	// Create daemon
	d, err := daemon.New(cfg)
	if err != nil {
		log.Fatalf("Failed to create daemon: %v", err)
	}

	// Setup signal handling
	ctx := daemon.SetupSignalHandler()

	// Run daemon (fullscreen TUI starts inside Run)
	if err := d.Run(ctx, absWatchDir); err != nil {
		log.Fatalf("Daemon error: %v", err)
	}
}
