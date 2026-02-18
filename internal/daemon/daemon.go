package daemon

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/sulejman/blabber/internal/analyzer"
	"github.com/sulejman/blabber/internal/clipboard"
	projectctx "github.com/sulejman/blabber/internal/context"
	"github.com/sulejman/blabber/internal/db"
	"github.com/sulejman/blabber/internal/history"
	"github.com/sulejman/blabber/internal/hotkey"
	"github.com/sulejman/blabber/internal/intelligence"
	"github.com/sulejman/blabber/internal/linter"
	"github.com/sulejman/blabber/internal/llm"
	"github.com/sulejman/blabber/internal/session"
	"github.com/sulejman/blabber/internal/tracer"
	"github.com/sulejman/blabber/internal/tts"
	"github.com/sulejman/blabber/internal/tui"
	"github.com/sulejman/blabber/internal/voice"
	"github.com/sulejman/blabber/internal/watcher"
)

// Config holds daemon configuration
type Config struct {
	// Settle time - wait this long after last change before analyzing (ms)
	SettleTimeMs int
	// Cooldown between speaking (ms)
	CooldownMs int
	// LLM configuration (direct API fallback)
	LLMConfig *llm.Config
	// Intelligence configuration (Claude Code CLI - preferred)
	IntelligenceConfig *intelligence.Config
	// TTS configuration
	TTSConfig tts.Config
	// File filter settings
	IgnorePatterns  []string
	WatchExtensions []string
	// Feedback mode: "errors-only", "balanced", "chatty"
	FeedbackMode string
	// Watch directory (for project context)
	WatchDir string
	// Debug mode - verbose logging
	Debug bool
	// Initial goals for the session (from CLI flag)
	InitialGoals []string
	// Session name for history (optional, defaults to "default")
	SessionName string
}

// DefaultConfig returns sensible defaults
func DefaultConfig() *Config {
	intCfg := intelligence.DefaultConfig()
	return &Config{
		SettleTimeMs:       2500, // Wait 2.5 seconds after last change
		CooldownMs:         8000, // Don't speak more than once per 8 seconds
		LLMConfig:          llm.DefaultConfig(),
		IntelligenceConfig: &intCfg,
		TTSConfig: tts.Config{
			Enabled: true,
			Speed:   1.2,
		},
		IgnorePatterns:  watcher.DefaultIgnorePatterns(),
		WatchExtensions: watcher.DefaultWatchExtensions(),
		FeedbackMode:    "balanced",
	}
}

// RecentChange tracks a recent file modification
type RecentChange struct {
	Path            string
	Timestamp       time.Time
	Content         []byte
	PreviousContent []byte // For detecting what actually changed
}

// Daemon orchestrates file watching and analysis
type Daemon struct {
	cfg            *Config
	watcher        *watcher.Watcher
	clipWatcher    *clipboard.Watcher
	hotkeyListener *hotkey.Listener // Push-to-talk (Cmd+Option)
	linters        *linter.Registry
	llmClient      *llm.Client
	intAnalyzer    *intelligence.Analyzer // Claude Code CLI (preferred)
	codeTracer     *tracer.Tracer
	projectCtx     *projectctx.ProjectContext
	sessionMgr     *session.Manager // Session state and project context
	historyStore   *history.Store   // Conversation history
	sessionID      string           // History session ID
	speaker        tts.Speaker
	voiceInput     *voice.Input  // Voice input
	dbConnector    *db.Connector // Database connectivity
	logger         *log.Logger
	statusBar      *tui.App

	// State
	mu              sync.Mutex
	recentChanges   []RecentChange
	lastChangeTime  time.Time
	lastSpeakTime   time.Time
	analyzing       bool
	pendingClipboard string // Clipboard content from double-copy, waiting for analysis

	// Cancellation for in-progress analysis
	analysisCancel   context.CancelFunc
	clipboardCancel  context.CancelFunc // Separate cancel for clipboard analysis

	// Voice input context
	voiceClipboardContext string // Selected text captured via simulated Cmd+C when voice starts
	voiceGeneralClipboard string // General clipboard content at voice start (from prior copy/double-copy)
}

// debug logs a message if debug mode is enabled
func (d *Daemon) debug(format string, args ...interface{}) {
	if d.cfg.Debug {
		d.logger.Printf("[DEBUG] "+format, args...)
	}
}

// New creates a new daemon instance
func New(cfg *Config) (*Daemon, error) {
	if cfg == nil {
		cfg = DefaultConfig()
	}

	w, err := watcher.New(cfg.IgnorePatterns, cfg.WatchExtensions)
	if err != nil {
		return nil, fmt.Errorf("failed to create watcher: %w", err)
	}

	// Logger: debug mode writes to a file; normal mode discards.
	// Raw stdout corrupts the Bubble Tea alternate screen.
	var logWriter *os.File
	logPrefix := ""
	logFlags := 0
	if cfg.Debug {
		logPrefix = "[blabberd] "
		logFlags = log.LstdFlags
		var err2 error
		logWriter, err2 = os.OpenFile("/tmp/blabberd-debug.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err2 != nil {
			logWriter = nil
		}
	}
	var logger *log.Logger
	if logWriter != nil {
		logger = log.New(logWriter, logPrefix, logFlags)
	} else {
		logger = log.New(io.Discard, "", 0)
	}

	// Initialize intelligence analyzer (Claude Code CLI - preferred)
	var intAnalyzer *intelligence.Analyzer
	var pCtx *projectctx.ProjectContext

	// Set up context debug logger if debug mode
	if cfg.Debug {
		projectctx.SetDebugLogger(func(format string, args ...any) {
			logger.Printf("[DEBUG] "+format, args...)
		})
	}

	if cfg.IntelligenceConfig != nil && cfg.IntelligenceConfig.Enabled && intelligence.IsAvailable() {
		workDir := cfg.WatchDir
		if workDir == "" {
			workDir = projectctx.GetWorkDir()
		}

		// Get or create project context
		pCtx, err = projectctx.GetOrCreate(workDir)
		if err != nil && cfg.Debug {
			logger.Printf("Warning: Failed to get project context: %v", err)
		}

		intAnalyzer, err = intelligence.New(*cfg.IntelligenceConfig, workDir)
		if err != nil && cfg.Debug {
			logger.Printf("Warning: Failed to create intelligence analyzer: %v", err)
		} else if cfg.Debug {
			logger.Println("Intelligence: Claude Code CLI (preferred)")
		}
	}

	// Initialize direct LLM client as fallback
	llmClient := llm.NewClient(cfg.LLMConfig)
	if cfg.Debug {
		if intAnalyzer == nil && !llmClient.Available() {
			logger.Println("Note: Install Claude Code CLI or set ANTHROPIC_API_KEY for smarter feedback")
		} else if intAnalyzer == nil && llmClient.Available() {
			logger.Println("Intelligence: Direct API (ANTHROPIC_API_KEY)")
		}
	}

	speaker := tts.NewSpeaker(cfg.TTSConfig)

	// Enable debug logging for Kokoro TTS if available
	if cfg.Debug {
		if ks, ok := speaker.(*tts.KokoroSpeaker); ok {
			ks.SetDebugLog(func(format string, args ...any) {
				logger.Printf("[DEBUG] "+format, args...)
			})
		}
	}

	d := &Daemon{
		cfg:           cfg,
		watcher:       w,
		linters:       linter.NewRegistry(),
		llmClient:     llmClient,
		intAnalyzer:   intAnalyzer,
		projectCtx:    pCtx,
		speaker:       speaker,
		logger:        logger,
		statusBar:     tui.New(),
		recentChanges: make([]RecentChange, 0),
	}

	// Initialize code tracer for the project
	workDir := cfg.WatchDir
	if workDir == "" {
		workDir = projectctx.GetWorkDir()
	}
	if workDir != "" {
		codeTracer, err := tracer.New(workDir)
		if err != nil && cfg.Debug {
			logger.Printf("Warning: Failed to create code tracer: %v", err)
		} else if err == nil {
			d.codeTracer = codeTracer
			if cfg.Debug {
				logger.Printf("Code tracer: initialized (%d functions)", len(codeTracer.ListFunctions()))
			}
		}
	}

	// Initialize clipboard watcher for double-copy detection and screenshots
	clipCfg := clipboard.DefaultConfig()
	clipCfg.Debug = cfg.Debug
	d.clipWatcher = clipboard.NewWatcher(clipCfg, d.handleDoubleCopy)
	d.clipWatcher.SetImageHandler(d.handleScreenshot)
	if cfg.Debug {
		d.clipWatcher.SetDebugLogger(func(format string, args ...any) {
			logger.Printf("[DEBUG] "+format, args...)
		})
		logger.Println("Clipboard watcher: ready (double-copy for text, screenshot for images)")
	}

	// Initialize voice input (push-to-talk with Right Alt/Option)
	var onPTTStart, onPTTEnd func()
	if voice.IsWhisperSetup() {
		voiceIn, err := voice.NewInput()
		if err != nil {
			if cfg.Debug {
				logger.Printf("Voice input: disabled (%v)", err)
			}
		} else {
			d.voiceInput = voiceIn
			// Wire audio level to TUI VU meter during recording
			voiceIn.SetAudioLevelCallback(func(level float32) {
				d.statusBar.ShowAudioLevel(level * 10) // Scale up for visibility
			})
			onPTTStart = d.handlePushToTalkStart
			onPTTEnd = d.handlePushToTalkEnd
			if cfg.Debug {
				logger.Println("Voice input: ready (hold Right Alt/Option to speak)")
			}
		}
	} else if cfg.Debug {
		logger.Println("Voice input: disabled (run 'blabberd --setup' to enable)")
	}

	// Set up hotkey listener (push-to-talk + Super+C clipboard trigger on Linux)
	d.hotkeyListener = hotkey.NewListener(onPTTStart, onPTTEnd)
	d.hotkeyListener.SetCopyHandler(d.handleSuperCopy)

	// Initialize session manager for project context and goals
	sessionMgr, err := session.NewManager(session.Config{
		WorkDir:      workDir,
		InitialGoals: cfg.InitialGoals,
		Debug:        cfg.Debug,
	})
	if err != nil {
		if cfg.Debug {
			logger.Printf("Session manager: disabled (%v)", err)
		}
	} else {
		d.sessionMgr = sessionMgr
		if cfg.Debug {
			logger.Printf("Session manager: initialized (new project: %v)", sessionMgr.IsNewProject())
		}

		// Set up LLM describer and generate description for new projects
		if intAnalyzer != nil {
			sessionMgr.SetDescriber(intAnalyzer.CallQuick)
			if sessionMgr.IsNewProject() {
				if cfg.Debug {
					logger.Printf("Generating project description with Claude...")
				}
				if err := sessionMgr.GenerateDescription(); err != nil && cfg.Debug {
					logger.Printf("Failed to generate project description: %v", err)
				}
			}
		}
	}

	// Initialize history store for conversation persistence
	histCfg := history.DefaultConfig()
	historyStore, err := history.New(histCfg)
	if err != nil {
		if cfg.Debug {
			logger.Printf("History store: disabled (%v)", err)
		}
	} else {
		d.historyStore = historyStore
		d.sessionID = history.GenerateSessionID(workDir, cfg.SessionName)
		if cfg.Debug {
			historyStore.SetDebugLogger(func(format string, args ...any) {
				logger.Printf("[history] "+format, args...)
			})
			logger.Printf("History store: initialized (session: %s)", d.sessionID)
		}
	}

	// Initialize database connector from .blabber.json or user config
	if blabberCfg := projectctx.LoadProjectConfig(workDir); blabberCfg != nil && len(blabberCfg.Databases) > 0 {
		var dbConfigs []db.DBConfig
		for _, dbCfg := range blabberCfg.Databases {
			dbConfigs = append(dbConfigs, db.DBConfig{
				Name:     dbCfg.Name,
				Driver:   dbCfg.Driver,
				DSN:      dbCfg.DSN,
				ReadOnly: dbCfg.ReadOnly,
			})
		}
		connector, err := db.NewConnector(dbConfigs)
		if err != nil {
			if cfg.Debug {
				logger.Printf("Database connector: failed (%v)", err)
			}
		} else {
			d.dbConnector = connector
			if cfg.Debug {
				connector.SetDebugLogger(func(format string, args ...any) {
					logger.Printf("[db] "+format, args...)
				})
				logger.Printf("Database connector: %d connection(s)", connector.ConnectionCount())
			}
		}
	}

	return d, nil
}

// Run starts the daemon and blocks until context is cancelled
func (d *Daemon) Run(ctx context.Context, watchDir string) error {
	absDir, err := filepath.Abs(watchDir)
	if err != nil {
		return fmt.Errorf("invalid watch directory: %w", err)
	}

	// Only show verbose startup info in debug mode
	if d.cfg.Debug {
		d.logger.Printf("Watching: %s", absDir)
		d.logger.Printf("Linters: %v", d.linters.AvailableLinters())
		d.logger.Printf("LLM (direct API): %v", d.llmClient.Available())
		d.logger.Printf("Intelligence (Claude CLI): %v", d.intAnalyzer != nil)
		d.logger.Printf("TTS: %s", d.speaker.Name())
		d.logger.Printf("Mode: %s, Settle: %dms, Cooldown: %dms", d.cfg.FeedbackMode, d.cfg.SettleTimeMs, d.cfg.CooldownMs)
		d.debug("=== Debug Mode Enabled ===")
		d.debug("Watch directory: %s", absDir)
		d.debug("Intelligence analyzer: %v", d.intAnalyzer != nil)
		if d.intAnalyzer != nil {
			d.debug("  Model: %s", d.cfg.IntelligenceConfig.Model)
			d.debug("  Timeout: %ds", d.cfg.IntelligenceConfig.TimeoutSecs)
			d.debug("  MaxBudget: %s", d.cfg.IntelligenceConfig.MaxBudget)
		}
		d.debug("Project context: %v", d.projectCtx != nil)
		if d.projectCtx != nil {
			d.debug("  Language: %s", d.projectCtx.Language)
			d.debug("  Framework: %s", d.projectCtx.Framework)
		}
		d.debug("LLM client available: %v", d.llmClient.Available())
		d.debug("Ignore patterns: %v", d.cfg.IgnorePatterns)
		d.debug("Watch extensions: %v", d.cfg.WatchExtensions)
	}

	// Start file watcher
	if err := d.watcher.Watch(ctx, absDir); err != nil {
		return fmt.Errorf("failed to start watcher: %w", err)
	}

	// Start clipboard watcher in background
	go func() {
		if err := d.clipWatcher.Watch(ctx); err != nil {
			d.logger.Printf("Clipboard watcher error: %v", err)
		}
	}()

	// Start hotkey listener for push-to-talk (Cmd+Option)
	if d.hotkeyListener != nil {
		go func() {
			if err := d.hotkeyListener.Listen(ctx); err != nil {
				if hotkey.IsAccessibilityError(err) {
					d.logger.Printf("Push-to-talk: %v", err)
					d.statusBar.LogError("Push-to-talk: " + err.Error())
				} else {
					d.logger.Printf("Hotkey listener error: %v", err)
				}
			}
		}()
	}

	// Start TUI status bar
	d.statusBar.Start()
	defer d.statusBar.Stop()

	// Populate header with component info
	ttsName := d.speaker.Name()
	llmName := "none"
	if d.intAnalyzer != nil && d.cfg.IntelligenceConfig != nil {
		ic := d.cfg.IntelligenceConfig
		quick := ic.ResolveQuickModel()
		deep := ic.ResolveDeepModel()
		if quick == deep {
			llmName = quick
		} else {
			llmName = fmt.Sprintf("%s/%s", quick, deep)
		}
	} else if d.llmClient.Available() {
		llmName = "API"
	}
	d.statusBar.SetComponentInfo(ttsName, llmName, d.cfg.FeedbackMode, absDir)

	// Announce project summary at startup
	if d.sessionMgr != nil && d.intAnalyzer != nil {
		go d.announceProjectStartup()
	}

	// Start history compaction worker if available
	if d.historyStore != nil && d.intAnalyzer != nil {
		summarizer := history.NewLLMSummarizer(d.intAnalyzer.CallQuick)
		// Add project context for better summaries
		if d.projectCtx != nil {
			summarizer.SetProjectContext(d.projectCtx.ForPrompt())
		}
		if d.cfg.Debug {
			summarizer.SetDebugLogger(func(format string, args ...any) {
				d.logger.Printf("[compaction] "+format, args...)
			})
		}
		d.historyStore.StartCompactionWorker(ctx, summarizer, history.DefaultCompactionConfig())
	}

	// Check for settled changes periodically
	settleTicker := time.NewTicker(200 * time.Millisecond)
	defer settleTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return d.shutdown()

		case <-d.statusBar.Done():
			// TUI quit (ctrl+c / esc) — trigger the same clean shutdown
			return d.shutdown()

		case event, ok := <-d.watcher.Events():
			if !ok {
				return nil
			}
			d.recordChange(event)

		case err, ok := <-d.watcher.Errors():
			if !ok {
				return nil
			}
			d.logger.Printf("Watcher error: %v", err)

		case <-settleTicker.C:
			d.checkAndAnalyze(ctx)
		}
	}
}

func (d *Daemon) shutdown() error {
	d.logger.Println("Shutting down...")
	// Stop TTS playback and release CGO resources
	d.speaker.Stop()
	d.speaker.Close()
	// Release voice input resources (audio device, Whisper recognizer)
	if d.voiceInput != nil {
		d.voiceInput.Close()
	}
	if d.historyStore != nil {
		d.historyStore.Close()
	}
	if d.dbConnector != nil {
		d.dbConnector.Close()
	}
	return d.watcher.Close()
}

// getConversationHistory returns formatted conversation history for prompt inclusion.
// Returns empty string if history is unavailable.
func (d *Daemon) getConversationHistory() string {
	if d.historyStore == nil || d.sessionID == "" {
		return ""
	}
	histCtx, err := d.historyStore.GetContext(context.Background(), d.sessionID)
	if err != nil {
		d.debug("Failed to get conversation history: %v", err)
		return ""
	}
	return histCtx.ForPrompt()
}

func (d *Daemon) recordChange(event watcher.FileEvent) {
	d.mu.Lock()
	defer d.mu.Unlock()

	// Update status bar
	d.statusBar.SetState(tui.StateDetected, "")
	d.statusBar.SetFile(filepath.Base(event.Path))

	filename := filepath.Base(event.Path)
	now := time.Now()

	// Check if this is a key project file that should trigger context refresh
	if d.sessionMgr != nil && isKeyProjectFile(filename) {
		d.debug("Key project file changed: %s, refreshing context", filename)
		go d.sessionMgr.RefreshProjectContext()
	}

	// Cancel any in-progress analysis - user is still editing
	if d.analysisCancel != nil {
		d.debug("Cancelling in-progress analysis due to new change")
		d.analysisCancel()
		d.analysisCancel = nil
	}

	d.debug("Change: %s", filename)

	// Update or add the change
	found := false
	for i, change := range d.recentChanges {
		if change.Path == event.Path {
			d.recentChanges[i].Timestamp = event.Timestamp
			d.recentChanges[i].PreviousContent = d.recentChanges[i].Content // Keep track of prev
			d.recentChanges[i].Content = event.Content
			found = true
			break
		}
	}
	if !found {
		d.recentChanges = append(d.recentChanges, RecentChange{
			Path:            event.Path,
			Timestamp:       event.Timestamp,
			Content:         event.Content,
			PreviousContent: event.PreviousContent, // From watcher
		})
	}

	d.lastChangeTime = now

	// Keep only recent changes (last 30 seconds)
	cutoff := now.Add(-30 * time.Second)
	filtered := d.recentChanges[:0]
	for _, c := range d.recentChanges {
		if c.Timestamp.After(cutoff) {
			filtered = append(filtered, c)
		}
	}
	d.recentChanges = filtered
}

// handleSuperCopy is called when Super+C is pressed (Linux).
// Reads the currently selected text (via PRIMARY selection), copies it
// to the clipboard, and triggers clipboard analysis.
func (d *Daemon) handleSuperCopy() {
	selected := clipboard.GetSelectedText()
	if selected == "" {
		// No selection — fall back to current clipboard content
		selected = clipboard.GetClipboard()
	}
	if selected == "" {
		return
	}

	// Also copy to clipboard so the user gets a normal copy
	clipboard.CopyToClipboard(selected)

	d.handleDoubleCopy(selected)
}

// handleDoubleCopy is called when the clipboard changes twice quickly
func (d *Daemon) handleDoubleCopy(content string) {
	d.statusBar.LogAction("Double-copy detected (%d chars)", len(content))
	d.statusBar.LogUser("%s", strings.ReplaceAll(content, "\n", " "))
	d.debug("handleDoubleCopy called with %d chars", len(content))

	d.mu.Lock()
	// Cancel any in-progress clipboard analysis
	if d.clipboardCancel != nil {
		d.debug("Cancelling previous clipboard analysis")
		d.clipboardCancel()
		d.clipboardCancel = nil
	}
	d.pendingClipboard = content

	// context.Background() is intentional: clipboard analysis should not be cancelled
	// by file-change context, only by a subsequent clipboard/screenshot action.
	ctx, cancel := context.WithCancel(context.Background())
	d.clipboardCancel = cancel
	d.mu.Unlock()

	// If we have an intelligence analyzer, process immediately
	if d.intAnalyzer != nil {
		d.debug("Intelligence analyzer available, calling analyzeClipboard")
		go d.analyzeClipboard(ctx, content) // Run in goroutine so we don't block
	} else {
		d.statusBar.LogError("No intelligence analyzer available")
		d.debug("intAnalyzer is nil, cannot analyze clipboard")
	}
}

// handleScreenshot is called when an image is detected on the clipboard
func (d *Daemon) handleScreenshot(imagePath string) {
	d.statusBar.LogAction("Screenshot detected")
	d.debug("handleScreenshot called with image: %s", imagePath)

	// Cancel any in-progress analysis
	d.mu.Lock()
	if d.clipboardCancel != nil {
		d.debug("Cancelling previous analysis")
		d.clipboardCancel()
		d.clipboardCancel = nil
	}
	// context.Background() is intentional: screenshot analysis should not be cancelled
	// by file-change context, only by a subsequent clipboard/screenshot action.
	ctx, cancel := context.WithCancel(context.Background())
	d.clipboardCancel = cancel
	d.mu.Unlock()

	// Analyze the screenshot
	if d.intAnalyzer != nil {
		go d.analyzeScreenshot(ctx, imagePath)
	} else {
		d.statusBar.LogError("No intelligence analyzer available")
		d.debug("intAnalyzer is nil, cannot analyze screenshot")
	}
}

// handlePushToTalkStart is called when Right Option is pressed (start recording)
func (d *Daemon) handlePushToTalkStart() {
	if d.voiceInput == nil || !d.voiceInput.Available() {
		d.statusBar.LogError("Voice input not available")
		return
	}

	// Stop any current speech
	d.speaker.Stop()

	// Suppress clipboard watcher — GetSelectedText simulates Cmd+C which
	// changes the pasteboard change count and would trigger false double-copy events.
	d.clipWatcher.Suppress()

	// Capture clipboard context before recording starts.
	// 1) General clipboard: whatever was last copied (could be from double-copy or normal Cmd+C)
	generalClip := clipboard.GetClipboard()

	// 2) Selected text: simulate Cmd+C to grab whatever is currently highlighted
	//    (this overwrites the clipboard, but we already captured it above)
	selectedText := clipboard.GetSelectedText()

	// Resume clipboard watcher now that we're done manipulating the clipboard
	d.clipWatcher.Resume()

	d.mu.Lock()
	d.voiceClipboardContext = selectedText
	d.voiceGeneralClipboard = generalClip
	d.mu.Unlock()

	if selectedText != "" {
		d.debug("Captured selected text context: %d chars", len(selectedText))
	}
	if generalClip != "" {
		d.debug("Captured general clipboard: %d chars", len(generalClip))
	}

	d.statusBar.LogAction("Listening... (release to send)")
	d.statusBar.SetState(tui.StateSpeaking, "Listening...")

	if err := d.voiceInput.StartListening(); err != nil {
		d.debug("Failed to start voice recording: %v", err)
		d.statusBar.LogError("Voice input failed: %v", err)
		d.statusBar.SetState(tui.StateWatching, "")
	}
}

// handlePushToTalkEnd is called when Right Option is released (stop recording and transcribe)
func (d *Daemon) handlePushToTalkEnd() {
	if d.voiceInput == nil || !d.voiceInput.IsListening() {
		return
	}

	d.statusBar.Log("Processing voice...")
	d.statusBar.SetState(tui.StateThinking, "Transcribing...")

	go func() {
		// Stop recording and transcribe
		text, err := d.voiceInput.StopListening()
		if err != nil {
			d.debug("Voice input error: %v", err)
			d.statusBar.LogError("Voice input failed: %v", err)
			d.statusBar.SetState(tui.StateWatching, "")
			return
		}

		if text == "" {
			d.statusBar.Log("No speech detected")
			d.statusBar.SetState(tui.StateWatching, "")
			return
		}

		d.statusBar.LogUser("%s", text)
		d.debug("Voice transcription: %s", text)

		// Check for goal management commands first
		if d.sessionMgr != nil {
			cmdType, arg := session.ParseVoiceCommand(text)
			switch cmdType {
			case session.CommandSetGoal:
				d.sessionMgr.AddGoal(arg)
				d.speak(fmt.Sprintf("Got it, your goal is %s", arg))
				return
			case session.CommandRemoveGoal:
				if d.sessionMgr.RemoveGoal(arg) {
					d.speak(fmt.Sprintf("Removed goal: %s", arg))
				} else {
					d.speak("I couldn't find that goal")
				}
				return
			case session.CommandClearGoals:
				d.sessionMgr.ClearGoals()
				d.speak("All goals cleared")
				return
			case session.CommandListGoals:
				goals := d.sessionMgr.GetGoals()
				if len(goals) == 0 {
					d.speak("You have no active goals")
				} else {
					d.speak(fmt.Sprintf("Your goals are: %s", strings.Join(goals, ", ")))
				}
				return
			case session.CommandSearchHistory:
				if d.historyStore != nil {
					results, serr := d.historyStore.Search(context.Background(), d.sessionID, arg)
					if serr != nil || len(results) == 0 {
						d.speak("I couldn't find anything about that in our history")
					} else {
						var sb strings.Builder
						sb.WriteString(fmt.Sprintf("Summarize these %d search results about %q in 1-2 sentences:\n", len(results), arg))
						for i, r := range results {
							if i >= 5 {
								break
							}
							content := r.Content
							if len(content) > 200 {
								content = content[:200] + "..."
							}
							sb.WriteString(fmt.Sprintf("- %s: %s\n", r.Role, content))
						}
						if d.intAnalyzer != nil {
							// context.Background() is intentional: search results should complete independently.
							summary, serr := d.intAnalyzer.CallQuick(context.Background(), sb.String())
							if serr == nil && summary != "" {
								d.speak(summary)
							} else {
								d.speak(fmt.Sprintf("Found %d results about %s", len(results), arg))
							}
						} else {
							d.speak(fmt.Sprintf("Found %d results about %s", len(results), arg))
						}
					}
				} else {
					d.speak("History search is not available")
				}
				return
			case session.CommandHelp:
				d.speak("You can say: my goal is X, clear goals, list goals, search history for X, status, or ask any question about your code")
				return
			case session.CommandStatus:
				info, about, goals, _ := d.sessionMgr.GetStartupContext()
				var parts []string
				if info != "" {
					parts = append(parts, "Project: "+info)
				}
				if about != "" {
					parts = append(parts, about)
				}
				if len(goals) > 0 {
					parts = append(parts, "Goals: "+strings.Join(goals, ", "))
				}
				if len(parts) > 0 {
					d.speak(strings.Join(parts, ". "))
				} else {
					d.speak("No project information available")
				}
				return
			}
		}

		// Process the voice input as a question
		if d.intAnalyzer != nil {
			d.statusBar.SetState(tui.StateThinking, "Processing...")

			// Log what context is being included
			d.mu.Lock()
			hasSel := d.voiceClipboardContext != ""
			hasClip := d.voiceGeneralClipboard != ""
			d.mu.Unlock()
			var ctxParts []string
			if hasSel {
				ctxParts = append(ctxParts, "selection")
			}
			if hasClip {
				ctxParts = append(ctxParts, "clipboard")
			}
			if len(ctxParts) > 0 {
				d.statusBar.Log("Context: %s", strings.Join(ctxParts, " + "))
			}

			// Build context-aware prompt
			prompt := d.buildVoicePrompt(text)
			d.debug("Voice prompt: %s", prompt)

			// context.Background() is intentional: voice commands should complete
			// regardless of file-change cancellation.
			response, err := d.intAnalyzer.CallDeep(context.Background(), prompt)
			if err != nil {
				d.debug("Failed to analyze voice input: %v", err)
				d.statusBar.LogError("Analysis failed")
				d.statusBar.SetState(tui.StateWatching, "")
				return
			}

			// Record the conversation in history
			d.recordConversation(text, response, "voice", "")

			// Speak the response
			if response != "" {
				d.speak(response)
			} else {
				d.statusBar.SetState(tui.StateWatching, "")
			}
		} else {
			d.statusBar.LogError("No analyzer available")
			d.statusBar.SetState(tui.StateWatching, "")
		}
	}()
}

// buildVoicePrompt constructs a context-aware prompt for voice questions.
// It includes clipboard/selection context and instructs the LLM to judge relevance.
func (d *Daemon) buildVoicePrompt(question string) string {
	var sb strings.Builder

	// Add conversation history FIRST (summaries + recent messages)
	if historyCtx := d.getConversationHistory(); historyCtx != "" {
		sb.WriteString(historyCtx)
	}

	// Add session context (project description + goals)
	if d.sessionMgr != nil {
		if ctx := d.sessionMgr.ForPrompt(); ctx != "" {
			sb.WriteString(ctx)
			sb.WriteString("\n")
		}
	}

	// Grab both clipboard sources and clear after use
	d.mu.Lock()
	selectedText := d.voiceClipboardContext
	generalClip := d.voiceGeneralClipboard
	d.voiceClipboardContext = ""
	d.voiceGeneralClipboard = ""
	d.mu.Unlock()

	// De-duplicate: if selected text equals clipboard, only show once
	if selectedText != "" && selectedText == generalClip {
		generalClip = ""
	}

	// Include the most recently edited file for additional context
	d.mu.Lock()
	var recentFile string
	if len(d.recentChanges) > 0 {
		recentFile = d.recentChanges[len(d.recentChanges)-1].Path
	}
	d.mu.Unlock()

	// Build context section — present everything, let LLM judge relevance
	hasContext := selectedText != "" || generalClip != "" || recentFile != ""
	if hasContext {
		sb.WriteString("--- Available context (use ONLY if relevant to the question) ---\n")

		if selectedText != "" {
			if len(selectedText) > 2000 {
				selectedText = selectedText[:2000] + "\n...[truncated]"
			}
			sb.WriteString("Currently selected text:\n```\n")
			sb.WriteString(selectedText)
			sb.WriteString("\n```\n\n")
		}

		if generalClip != "" {
			if len(generalClip) > 2000 {
				generalClip = generalClip[:2000] + "\n...[truncated]"
			}
			sb.WriteString("Clipboard content (from a recent copy):\n```\n")
			sb.WriteString(generalClip)
			sb.WriteString("\n```\n\n")
		}

		if recentFile != "" {
			sb.WriteString(fmt.Sprintf("Last edited file: %s\n\n", recentFile))
		}

		sb.WriteString("--- End of context ---\n\n")
	}

	// The question itself
	sb.WriteString(fmt.Sprintf("User asked via voice: %s\n\n", question))
	sb.WriteString("Provide a helpful, concise spoken response. If the context above (selected text, clipboard, recent file) is relevant to the question, use it. If not, ignore it and answer based on your knowledge and the project/conversation context.")

	return sb.String()
}

// announceProjectStartup generates and speaks a project summary at startup
func (d *Daemon) announceProjectStartup() {
	time.Sleep(1 * time.Second) // Let startup complete

	projectInfo, about, goals, isNew := d.sessionMgr.GetStartupContext()
	if projectInfo == "" {
		return
	}

	// Show user we're generating the announcement
	d.statusBar.SetState(tui.StateThinking, "Loading project...")

	var prompt string
	if isNew {
		// New project - ask Claude to analyze and summarize
		prompt = fmt.Sprintf(`Generate a 1-2 sentence spoken introduction for this new project.

Project: %s

Rules:
- Output ONLY the introduction text, nothing else
- No quotes, no examples, no explanations
- Natural spoken language, no markdown
- Briefly describe what the project appears to be`, projectInfo)
	} else {
		// Existing project - summarize what we know
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("Generate a 1-2 sentence spoken summary for this project.\n\nProject: %s\n", projectInfo))

		if about != "" {
			sb.WriteString(fmt.Sprintf("About: %s\n", about))
		}

		if len(goals) > 0 {
			sb.WriteString(fmt.Sprintf("Current goals: %s\n", strings.Join(goals, ", ")))
		}

		sb.WriteString("\nRules:\n")
		sb.WriteString("- Output ONLY the summary text, nothing else\n")
		sb.WriteString("- No quotes, no examples, no explanations\n")
		sb.WriteString("- Natural spoken language, no markdown\n")
		sb.WriteString("- Mention current goal if any")

		prompt = sb.String()
	}

	d.statusBar.LogAction("Generating project summary...")
	d.debug("Generating startup announcement...")
	promptPreview := prompt
	if len(promptPreview) > 200 {
		promptPreview = promptPreview[:200] + "..."
	}
	d.debug("Prompt: %s", promptPreview)

	// context.Background() is intentional: startup announcement should complete
	// independently of the file-watching context.
	response, err := d.intAnalyzer.CallQuick(context.Background(), prompt)
	if err != nil {
		d.debug("Failed to generate startup announcement: %v", err)
		d.statusBar.SetState(tui.StateWatching, "")
		return
	}

	d.debug("Claude response: %s", response)
	if response != "" {
		d.speak(response)
	} else {
		d.debug("Empty response from Claude, skipping announcement")
		d.statusBar.SetState(tui.StateWatching, "")
	}
}

// analyzeScreenshot processes a screenshot image
func (d *Daemon) analyzeScreenshot(ctx context.Context, imagePath string) {
	d.debug("=== Analyzing Screenshot ===")
	d.debug("Image path: %s", imagePath)

	if ctx.Err() != nil {
		d.debug("Screenshot analysis cancelled before start")
		return
	}

	if d.intAnalyzer == nil {
		d.statusBar.LogError("No intelligence analyzer")
		return
	}

	d.statusBar.SetState(tui.StateThinking, "Screenshot")

	historyCtx := d.getConversationHistory()
	feedback, err := d.intAnalyzer.AnalyzeImage(ctx, imagePath, historyCtx)
	if err != nil {
		d.statusBar.LogError("%v", err)
		d.statusBar.SetState(tui.StateWatching, "")
		return
	}

	if ctx.Err() != nil {
		d.debug("Screenshot analysis cancelled after response")
		d.statusBar.SetState(tui.StateWatching, "")
		return
	}

	d.debug("Screenshot response: %s", feedback)

	// Record conversation in history
	d.recordConversation("[Screenshot analysis]", feedback, "screenshot", imagePath)

	if feedback != "" {
		d.speak(feedback)
	} else {
		d.statusBar.SetState(tui.StateWatching, "")
	}

	// Clean up temp file
	os.Remove(imagePath)
}

// analyzeClipboard processes clipboard content from double-copy
func (d *Daemon) analyzeClipboard(ctx context.Context, content string) {
	d.debug("Analyzing clipboard content...")
	d.debug("=== Analyzing Clipboard (Double-Copy) ===")
	d.debug("Content length: %d chars", len(content))
	d.debug("Content preview: %s", truncateString(content, 100))

	// Check for cancellation at start
	if ctx.Err() != nil {
		d.debug("Clipboard analysis cancelled before start")
		return
	}

	// Verify we have an intelligence analyzer
	if d.intAnalyzer == nil {
		d.statusBar.LogError("No intelligence analyzer")
		return
	}

	// Check if content looks like a function name or code
	var prompt strings.Builder

	// Add conversation history first so the model can chain interactions
	if historyCtx := d.getConversationHistory(); historyCtx != "" {
		prompt.WriteString(historyCtx)
	}

	// Add project context
	if d.projectCtx != nil {
		prompt.WriteString(d.projectCtx.ForPrompt())
		prompt.WriteString("\n")
	}

	// Shared instruction suffix — tells the model to consider conversation history
	const chainHint = " If this relates to something discussed earlier in the conversation, connect your answer to that context."

	// Check if we can trace this as a function
	if d.codeTracer != nil {
		// Try to identify a function name in the clipboard
		funcName := extractFunctionName(content)
		if funcName != "" {
			d.debug("Detected function name: %s, tracing...", funcName)
			graph := d.codeTracer.Trace(funcName, 3)
			if len(graph.Functions) > 0 {
				d.debug("Traced %d functions in call graph", len(graph.Functions))
				prompt.WriteString(graph.ForPrompt())
				prompt.WriteString("\nExplain what this function does based on the call trace above. Be concise but thorough." + chainHint)
			} else {
				d.debug("Function not found in project, using raw clipboard")
				prompt.WriteString("User copied (double-copy to analyze):\n```\n")
				prompt.WriteString(content)
				prompt.WriteString("\n```\n\n")
				prompt.WriteString("Focus on explaining the copied text above. If it's an error or log, explain the cause. If it's code, explain what it does. Be concise." + chainHint)
			}
		} else {
			// Not a function name, treat as generic content
			prompt.WriteString("User copied (double-copy to analyze):\n```\n")
			prompt.WriteString(content)
			prompt.WriteString("\n```\n\n")
			prompt.WriteString("Focus on explaining the copied text above. If it's an error or log, explain the cause. If it's code, explain what it does. Be concise." + chainHint)
		}
	} else {
		// No tracer, just analyze the content
		prompt.WriteString("User copied (double-copy to analyze):\n```\n")
		prompt.WriteString(content)
		prompt.WriteString("\n```\n\n")
		prompt.WriteString("Focus on explaining the copied text above. If it's an error or log, explain the cause. If it's code, explain what it does. Be concise." + chainHint)
	}

	// Check for cancellation before calling Claude
	if ctx.Err() != nil {
		d.debug("Clipboard analysis cancelled before Claude call")
		return
	}

	// Call intelligence
	promptStr := prompt.String()
	d.statusBar.SetState(tui.StateThinking, "Claude")
	d.debug("Full prompt:\n%s", promptStr)

	feedback, err := d.intAnalyzer.CallDeep(ctx, promptStr)
	if err != nil {
		d.statusBar.LogError("%v", err)
		d.statusBar.SetState(tui.StateWatching, "")
		return
	}

	// Check for cancellation after Claude response (before speaking)
	if ctx.Err() != nil {
		d.debug("Clipboard analysis cancelled after Claude response (not speaking)")
		d.statusBar.SetState(tui.StateWatching, "")
		return
	}

	d.debug("Response: %s", feedback)

	// Record conversation in history
	d.recordConversation(content, feedback, "clipboard", "")

	// Speak the result
	if feedback != "" {
		d.speak(feedback)
	} else {
		d.statusBar.SetState(tui.StateWatching, "")
	}

	// Clear pending clipboard
	d.mu.Lock()
	d.pendingClipboard = ""
	d.mu.Unlock()
}

// extractFunctionName tries to identify a function name from clipboard content
func extractFunctionName(content string) string {
	content = strings.TrimSpace(content)

	// If it's just a word (function name)
	if !strings.Contains(content, " ") && !strings.Contains(content, "\n") {
		// Remove common prefixes/suffixes
		name := strings.TrimPrefix(content, "func ")
		name = strings.TrimPrefix(name, "def ")
		name = strings.TrimPrefix(name, "function ")
		// Remove parentheses if present
		if idx := strings.Index(name, "("); idx > 0 {
			name = name[:idx]
		}
		if isValidIdentifier(name) {
			return name
		}
	}

	// Try to extract function name from "func name(" pattern
	if strings.Contains(content, "func ") {
		lines := strings.Split(content, "\n")
		for _, line := range lines {
			if strings.Contains(line, "func ") {
				// Extract name after "func " and before "("
				start := strings.Index(line, "func ") + 5
				rest := line[start:]
				// Skip receiver if present
				if strings.HasPrefix(rest, "(") {
					if end := strings.Index(rest, ")"); end > 0 {
						rest = strings.TrimSpace(rest[end+1:])
					}
				}
				if idx := strings.Index(rest, "("); idx > 0 {
					name := strings.TrimSpace(rest[:idx])
					if isValidIdentifier(name) {
						return name
					}
				}
			}
		}
	}

	return ""
}

func isValidIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_') {
				return false
			}
		} else {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
				return false
			}
		}
	}
	return true
}

func truncateString(s string, maxLen int) string {
	s = strings.ReplaceAll(s, "\n", "\\n")
	if len(s) > maxLen {
		return s[:maxLen] + "..."
	}
	return s
}

func (d *Daemon) checkAndAnalyze(ctx context.Context) {
	d.mu.Lock()

	// Nothing to analyze
	if len(d.recentChanges) == 0 {
		d.mu.Unlock()
		return
	}

	// Still editing - wait for settle
	settleTime := time.Duration(d.cfg.SettleTimeMs) * time.Millisecond
	if time.Since(d.lastChangeTime) < settleTime {
		d.mu.Unlock()
		return
	}

	// Already analyzing
	if d.analyzing {
		d.mu.Unlock()
		return
	}

	// Cooldown check
	cooldown := time.Duration(d.cfg.CooldownMs) * time.Millisecond
	if time.Since(d.lastSpeakTime) < cooldown {
		d.mu.Unlock()
		return
	}

	// Grab changes and clear
	changes := make([]RecentChange, len(d.recentChanges))
	copy(changes, d.recentChanges)
	d.recentChanges = d.recentChanges[:0]
	d.analyzing = true

	// Update status bar
	d.statusBar.SetState(tui.StateAnalyzing, fmt.Sprintf("%d file(s)", len(changes)))

	// Create cancellable context for this analysis
	analysisCtx, cancel := context.WithCancel(ctx)
	d.analysisCancel = cancel
	d.mu.Unlock()

	// Analyze in background
	go func() {
		d.analyzeChanges(analysisCtx, changes)
		d.mu.Lock()
		d.analyzing = false
		d.mu.Unlock()
		d.statusBar.SetState(tui.StateWatching, "")
	}()
}

func (d *Daemon) analyzeChanges(ctx context.Context, changes []RecentChange) {
	if len(changes) == 0 {
		return
	}

	// Check for cancellation
	if ctx.Err() != nil {
		d.debug("Analysis cancelled before start")
		return
	}

	d.debug("Analyzing %d file(s)...", len(changes))

	// Run linters on all changed files
	var allIssues []linter.Issue
	var analyzedFiles []string

	for _, change := range changes {
		// Check for cancellation between files
		if ctx.Err() != nil {
			d.debug("Analysis cancelled during linting")
			return
		}
		results := d.linters.Analyze(ctx, change.Path, change.Content)
		for _, result := range results {
			if result.Error == nil {
				allIssues = append(allIssues, result.Issues...)
			}
		}
		analyzedFiles = append(analyzedFiles, filepath.Base(change.Path))
	}

	// Check for cancellation before generating feedback
	if ctx.Err() != nil {
		d.debug("Analysis cancelled before feedback generation")
		return
	}

	// Count errors and warnings
	errors, warnings := 0, 0
	for _, issue := range allIssues {
		switch issue.Severity {
		case linter.SeverityError:
			errors++
		case linter.SeverityWarning:
			warnings++
		}
	}

	d.debug("Found %d errors, %d warnings in %v", errors, warnings, analyzedFiles)

	// Generate feedback
	feedback := d.generateFeedback(ctx, changes, allIssues)

	// Check for cancellation before speaking
	if ctx.Err() != nil {
		d.debug("Analysis cancelled before speaking")
		return
	}

	if feedback != "" {
		d.speak(feedback)
	}
}

func (d *Daemon) generateFeedback(ctx context.Context, changes []RecentChange, issues []linter.Issue) string {
	d.debug("=== Generating Feedback ===")
	d.debug("Changes: %d, Issues: %d", len(changes), len(issues))

	// Count issues
	errors := 0
	for _, issue := range issues {
		if issue.Severity == linter.SeverityError {
			errors++
		}
	}
	d.debug("Error count: %d", errors)

	// Extract user intent from comments in changed lines
	latestChange := changes[len(changes)-1]
	intent := analyzer.ExtractIntentFromChange(latestChange.Content, latestChange.PreviousContent, latestChange.Path)
	hasIntent := intent.HasMeaningfulIntent()

	if hasIntent {
		d.debug("User intent detected:")
		d.debug("  Summary: %s", intent.Summary)
		d.debug("  Questions: %v", intent.Questions)
		d.debug("  TODOs: %v", intent.TODOs)
		d.debug("  Comments: %v", intent.Comments)
	}

	// Note: Clipboard context from double-copy is now handled separately via handleDoubleCopy
	// This function only handles file change analysis

	// Try intelligence analyzer first (Claude Code CLI) - for errors OR questions/intent
	shouldUseIntelligence := errors > 0 || hasIntent
	if d.intAnalyzer != nil && shouldUseIntelligence {
		d.debug("Trying Claude Code CLI intelligence (errors=%d, hasIntent=%v)...", errors, hasIntent)
		d.statusBar.SetState(tui.StateThinking, "Claude")
		feedback := d.getIntelligenceFeedback(ctx, changes, issues, intent)
		if feedback != "" {
			d.debug("Got intelligence feedback: %s", feedback)
			return feedback
		}
		d.debug("Intelligence returned empty, falling back...")
	} else if d.intAnalyzer == nil {
		d.debug("Intelligence analyzer not available")
	} else {
		d.debug("No errors, no intent, and no clipboard context, skipping intelligence")
	}

	// Fall back to direct LLM if available
	if d.llmClient.Available() {
		d.debug("Trying direct LLM API...")
		d.statusBar.SetState(tui.StateThinking, "LLM")
		feedback := d.getLLMFeedback(ctx, changes, issues)
		if feedback != "" {
			d.debug("Got LLM feedback: %s", feedback)
			return feedback
		}
		d.debug("LLM returned empty")
	} else {
		d.debug("Direct LLM not available")
	}

	// Fallback to simple feedback
	if errors > 0 {
		if len(changes) == 1 {
			filename := filepath.Base(changes[0].Path)
			if errors == 1 {
				for _, issue := range issues {
					if issue.Severity == linter.SeverityError {
						return fmt.Sprintf("%s has an error: %s", filename, simplifyMessage(issue.Message))
					}
				}
			}
			return fmt.Sprintf("%s has %d errors", filename, errors)
		}
		return fmt.Sprintf("Found %d errors across your changes", errors)
	}

	// No errors - only give positive feedback in chatty mode
	if d.cfg.FeedbackMode == "chatty" {
		if len(changes) == 1 {
			return fmt.Sprintf("%s looks good", filepath.Base(changes[0].Path))
		}
		return "Changes look good"
	}

	return ""
}

func (d *Daemon) getLLMFeedback(ctx context.Context, changes []RecentChange, issues []linter.Issue) string {
	// Use the most recent change's content
	latestChange := changes[len(changes)-1]

	// Extract user intent from comments in changed lines only
	intent := analyzer.ExtractIntentFromChange(latestChange.Content, latestChange.PreviousContent, latestChange.Path)

	// Log what we found
	if intent.Summary != "" {
		d.debug("User intent: %s", intent.Summary)
	}

	// Convert issues
	llmIssues := make([]llm.IssueInfo, 0)
	for _, issue := range issues {
		if issue.Severity >= linter.SeverityWarning {
			llmIssues = append(llmIssues, llm.IssueInfo{
				Line:    issue.Line,
				Message: issue.Message,
			})
		}
	}

	// In errors-only mode, skip if no errors
	if d.cfg.FeedbackMode == "errors-only" && len(llmIssues) == 0 {
		return ""
	}

	// In balanced mode, only provide feedback if:
	// - There are errors, OR
	// - User has expressed intent (we can give relevant feedback)
	if d.cfg.FeedbackMode == "balanced" && len(llmIssues) == 0 && !intent.HasMeaningfulIntent() {
		return ""
	}

	// Select tier based on context
	tier := llm.TierInstant
	if len(issues) == 0 && intent.HasMeaningfulIntent() {
		// For intent-based feedback without errors, use smarter model
		tier = llm.TierAsync
	}

	// Build context string with intent
	var contextParts []string
	if intent.Summary != "" {
		contextParts = append(contextParts, fmt.Sprintf("intent: %s", intent.Summary))
	}
	if len(intent.TODOs) > 0 {
		contextParts = append(contextParts, fmt.Sprintf("todos: %d", len(intent.TODOs)))
	}
	if len(intent.Questions) > 0 {
		contextParts = append(contextParts, fmt.Sprintf("questions: %d", len(intent.Questions)))
	}

	req := llm.AnalysisRequest{
		FilePath: latestChange.Path,
		Content:  latestChange.Content,
		Issues:   llmIssues,
		Tier:     tier,
		Language: strings.Join(contextParts, " | "),
	}

	resp, err := d.llmClient.Analyze(ctx, req)
	if err != nil {
		d.debug("LLM error: %v", err)
		return ""
	}

	// Handle SKIP response - LLM decided nothing worth saying
	feedback := strings.TrimSpace(resp.Suggestion)
	if strings.ToUpper(feedback) == "SKIP" || feedback == "" {
		d.debug("LLM chose to skip (nothing meaningful to say)")
		return ""
	}

	return feedback
}

func (d *Daemon) speak(message string) {
	d.mu.Lock()
	d.lastSpeakTime = time.Now()
	d.mu.Unlock()

	// Stop any current speech before starting new one
	d.speaker.Stop()

	// Update status bar
	shortMsg := message
	if len(shortMsg) > 40 {
		shortMsg = shortMsg[:37] + "..."
	}
	d.statusBar.SetState(tui.StateSpeaking, shortMsg)

	// Log the spoken response to the conversation area
	d.statusBar.LogBlabber("%s", message)

	d.debug("Speaking: %s", message)
	done, err := d.speaker.Speak(message)
	if err != nil {
		d.debug("TTS error: %v", err)
		d.statusBar.SetState(tui.StateWatching, "")
		return
	}

	// Return to watching state when speech actually completes
	go func() {
		<-done
		d.statusBar.SetState(tui.StateWatching, "")
	}()
}

func (d *Daemon) getIntelligenceFeedback(ctx context.Context, changes []RecentChange, issues []linter.Issue, intent *analyzer.UserIntent) string {
	d.debug("--- getIntelligenceFeedback ---")

	if d.intAnalyzer == nil {
		d.debug("No intelligence analyzer available")
		return ""
	}

	// Use the most recent change
	latestChange := changes[len(changes)-1]
	d.debug("Latest change: %s", latestChange.Path)

	// Build error summary from linter issues
	var errorLines []string
	for _, issue := range issues {
		if issue.Severity == linter.SeverityError {
			errorLines = append(errorLines, fmt.Sprintf("Line %d: %s", issue.Line, issue.Message))
		}
	}

	d.debug("Error lines: %d", len(errorLines))
	for i, line := range errorLines {
		d.debug("  [%d] %s", i+1, line)
	}

	// Check if we have anything to ask about
	hasErrors := len(errorLines) > 0
	hasIntent := intent != nil && intent.HasMeaningfulIntent()

	if !hasErrors && !hasIntent {
		d.debug("No errors and no intent, skipping")
		return ""
	}

	// Build a prompt with context
	var sb strings.Builder
	if d.projectCtx != nil {
		d.debug("Including project context")
		sb.WriteString(d.projectCtx.ForPrompt())
		sb.WriteString("\n")
	} else {
		d.debug("No project context available")
	}
	sb.WriteString(fmt.Sprintf("File: %s\n\n", latestChange.Path))

	// Add errors if any
	if hasErrors {
		sb.WriteString("Linter errors:\n")
		sb.WriteString(strings.Join(errorLines, "\n"))
		sb.WriteString("\n\n")
	}

	// Add user intent/questions if any
	if hasIntent {
		d.debug("Including user intent in prompt")
		if len(intent.Questions) > 0 {
			sb.WriteString("User is asking:\n")
			for _, q := range intent.Questions {
				sb.WriteString(fmt.Sprintf("- %s\n", q))
			}
			sb.WriteString("\n")
		}
		if len(intent.TODOs) > 0 {
			sb.WriteString("TODOs found:\n")
			for _, t := range intent.TODOs {
				sb.WriteString(fmt.Sprintf("- %s\n", t))
			}
			sb.WriteString("\n")
		}
		if len(intent.Comments) > 0 && len(intent.Questions) == 0 {
			sb.WriteString("User comment:\n")
			sb.WriteString(intent.Summary)
			sb.WriteString("\n\n")
		}
	}

	// Build the final instruction based on what we have
	if hasErrors && hasIntent {
		sb.WriteString("Address the errors and answer the user's question. Use tools to explore the codebase if needed. Be concise but helpful.")
	} else if hasErrors {
		sb.WriteString("Summarize these errors and suggest how to fix them. Be concise but helpful.")
	} else if hasIntent {
		sb.WriteString("Answer the user's question or address their comment. Use Read, Grep, Glob tools to explore the codebase and find the relevant code. Be concise but helpful.")
	}

	prompt := sb.String()
	d.debug("Prompt length: %d chars", len(prompt))
	d.debug("Prompt preview:\n%s", prompt)

	// Call Claude Code CLI with cache (file-change analysis benefits from caching)
	// and retry (transient errors are common with CLI invocations)
	d.debug("Calling Claude Code CLI...")
	feedback, err := d.intAnalyzer.CallQuickWithRetry(ctx, prompt, 1)
	if err != nil {
		d.debug("Intelligence error: %v", err)
		return ""
	}

	d.debug("Got feedback: %s", feedback)

	// Record file change feedback in history
	if feedback != "" {
		userContext := fmt.Sprintf("[File change: %s]", latestChange.Path)
		if hasIntent && intent.Summary != "" {
			userContext = intent.Summary
		}
		d.recordConversation(userContext, feedback, "file_change", latestChange.Path)
	}

	return feedback
}

// keyProjectFiles are files that when changed should trigger a project context refresh
var keyProjectFiles = map[string]bool{
	"package.json":    true,
	"go.mod":          true,
	"Cargo.toml":      true,
	"mix.exs":         true,
	".blabber.json":   true,
	"tsconfig.json":   true,
	"pyproject.toml":  true,
	"requirements.txt": true,
}

func isKeyProjectFile(filename string) bool {
	return keyProjectFiles[filename]
}

// dbQueryRe matches <db-query name="dbname">SQL</db-query> tags in Claude responses
var dbQueryRe = regexp.MustCompile(`<db-query\s+name="([^"]+)">([\s\S]*?)</db-query>`)

// buildDBContext returns schema information for available databases
func (d *Daemon) buildDBContext() string {
	if d.dbConnector == nil {
		return ""
	}

	var sb strings.Builder
	sb.WriteString("Available databases:\n")
	for _, name := range d.dbConnector.ListDatabases() {
		schema, err := d.dbConnector.GetSchema(context.Background(), name)
		if err != nil {
			sb.WriteString(fmt.Sprintf("- %s (schema unavailable)\n", name))
		} else {
			sb.WriteString(fmt.Sprintf("- %s:\n%s\n", name, schema))
		}
	}
	sb.WriteString("\nTo query a database, respond with: <db-query name=\"dbname\">SQL QUERY</db-query>\n\n")
	return sb.String()
}

// executeDBQueries finds and executes <db-query> tags in a Claude response,
// returning results to feed back to Claude for a final answer.
func (d *Daemon) executeDBQueries(response string) string {
	if d.dbConnector == nil {
		return ""
	}

	matches := dbQueryRe.FindAllStringSubmatch(response, -1)
	if len(matches) == 0 {
		return ""
	}

	var results strings.Builder
	for _, match := range matches {
		dbName := match[1]
		query := strings.TrimSpace(match[2])
		d.debug("Executing DB query on %s: %s", dbName, query)

		result, err := d.dbConnector.Query(context.Background(), dbName, query)
		if err != nil {
			results.WriteString(fmt.Sprintf("Query on %s failed: %v\n", dbName, err))
		} else {
			results.WriteString(fmt.Sprintf("Results from %s:\n%s\n", dbName, result))
		}
	}

	return results.String()
}

func simplifyMessage(msg string) string {
	if len(msg) > 80 {
		msg = msg[:80] + "..."
	}
	return msg
}

// recordConversation saves a user question and assistant response to history
func (d *Daemon) recordConversation(userMsg, assistantMsg, source, filePath string) {
	if d.historyStore == nil || d.sessionID == "" {
		return
	}

	ctx := context.Background()

	// Record user message
	if userMsg != "" {
		if err := d.historyStore.AddMessage(ctx, history.Message{
			SessionID: d.sessionID,
			Role:      "user",
			Content:   userMsg,
			Source:    source,
			FilePath:  filePath,
		}); err != nil {
			d.debug("Failed to record user message: %v", err)
		}
	}

	// Record assistant response
	if assistantMsg != "" {
		if err := d.historyStore.AddMessage(ctx, history.Message{
			SessionID: d.sessionID,
			Role:      "assistant",
			Content:   assistantMsg,
			Source:    source,
			FilePath:  filePath,
		}); err != nil {
			d.debug("Failed to record assistant message: %v", err)
		}
	}
}


