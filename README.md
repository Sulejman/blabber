# Blabber

**Your coding buddy that talks back.**

Blabber is a voice-first companion for developers who want to stay in the zone. It watches your code, listens when you talk, and speaks helpful feedback out loud — so you never have to leave your editor to ask a question, look up an error, or figure out what went wrong.

You write the code. You make the decisions. Blabber just keeps you informed while your hands stay on the keyboard.

## Why Blabber?

AI coding agents are powerful, but they shift the developer's role from *writing code* to *reviewing code someone else wrote*. Over time, that erodes the hard skills, deep understanding, and architectural intuition that make you a good engineer.

Blabber takes a different approach: **you stay in control**. You write every line. Blabber watches over your shoulder and speaks up when something looks off — like a knowledgeable friend pair-programming with you. It tells you about errors, answers your questions, and explains things you copy or screenshot, but it never touches your code.

This matters because:

- **You keep your skills sharp.** Writing code yourself keeps your mental model of the system intact. You understand why things work, not just that they work.
- **You own what you ship.** Every line in your codebase is something you wrote and understood. No mystery code, no "the AI did this and I'm not sure why."
- **You stay in flow.** Voice feedback means no context-switching to chat windows, browser tabs, or terminal output. Information comes to you.
- **You decide what's important.** Blabber suggests — you decide. It never modifies files, creates PRs, or takes autonomous action.

## What It Does

Blabber runs in your terminal as a fullscreen TUI. It monitors your project and gives you voice feedback through several channels:

**Watches your files.** Save a file and Blabber runs linters, detects errors, notices your TODO comments and questions in code, and speaks a brief summary. Fast model (haiku by default) keeps latency low.

**Listens to your voice.** Hold Right Option and ask a question about your code. Blabber captures what you say (local Whisper STT), grabs your selected text for context, and responds with a spoken answer. Uses the deep model (sonnet by default) for thorough answers.

**Analyzes what you copy.** Double-tap Cmd+C on any text — an error message, a function name, a code snippet — and Blabber explains it out loud. It traces call graphs for function names and connects to your conversation history for follow-up questions.

**Reads your screenshots.** Take a screenshot to clipboard (Cmd+Ctrl+Shift+4) and Blabber describes what it sees — UI layout, error dialogs, code on screen — and suggests fixes if relevant.

**Remembers the conversation.** All interactions are stored in a local session history. When you ask a follow-up question, Blabber knows what you were just talking about. Old conversations are automatically compacted into summaries so context stays relevant.

## The TUI

Blabber takes over your terminal with a fullscreen interface:

```
  Blabber - Your Coding Buddy

  ● TTS: kokoro    ● LLM: haiku/sonnet    ● Mode: balanced
  ● Dir: /Users/you/project

  Wave: ⣾ calm  ⣾ detected  ⣾ analyzing  ⣾ thinking  ⣾ speaking
  Tips: Hold Right Option to speak | Double-copy to analyze | Ctrl+C / Esc to quit

  ▶ File changed: src/auth.go
  ◆ Double-copy detected! (248 chars)
  ◇ This function handles JWT token validation. The expiry check on line 42
    looks correct but the issuer claim is never verified — add an iss check.
  ◆ Heard: "what about the refresh token logic"
  ◇ The refresh token is generated in generateTokenPair on line 78 but there's
    no rotation — each refresh reuses the same token. Consider issuing a new
    refresh token on each use to limit the window if one is compromised.

 ⣀⣤⣴⣶⣷⣾⣿⣿⣾⣷⣶⣴⣤⣀⡀⣀⣤⣴⣶⣷⣾⣿⣿⣾⣷⣶⣴⣤⣀ watching
```

The wave bar at the bottom shows what Blabber is doing — green when calm, cyan when a change is detected, blue while analyzing, magenta while thinking, yellow while speaking. During voice recording, it becomes a VU meter showing your mic level.

The log area scrolls and color-codes entries: cyan for actions you triggered, green for what you said, yellow for Blabber's responses, red for errors.

## How It Works

```
  You edit code
       │
       ▼
  ┌──────────┐    ┌─────────┐    ┌───────────────┐    ┌───────────┐
  │ Watcher  │───▶│ Linters │───▶│ Claude CLI    │───▶│ Kokoro    │
  │(fsnotify)│    │(go,tsc) │    │(haiku/sonnet) │    │  TTS      │
  └──────────┘    └─────────┘    └───────────────┘    └─────┬─────┘
                                                            │
  You speak ───────────────────▶ Whisper STT ──┐            ▼
  You double-copy ─────────────────────────────┤      You hear
  You screenshot ──────────────────────────────┘      feedback
```

1. **File watcher** (fsnotify) monitors your project. When you save, it waits for you to stop typing (2.5s settle time), then proceeds.
2. **Linters** run on the changed file — `go build`/`go vet` for Go, `tsc`/`eslint` for TypeScript, `ruff`/`flake8` for Python, `mix compile` for Elixir.
3. **Intelligence layer** sends the linter output, your code context, TODO comments, and any questions-in-comments to Claude CLI. File changes use the fast model; voice, clipboard, and screenshots use the deep model.
4. **Kokoro TTS** (sherpa-onnx, native Go via CGO) streams audio — playback starts within ~100ms, before generation finishes. Falls back to macOS `say` if models aren't installed.

Voice and clipboard inputs skip the watcher/linter path and go straight to the intelligence layer with richer context (conversation history, selected text, project structure).

## Installation

```bash
# Clone and build
git clone https://github.com/sulejman/blabber.git
cd blabber
make install

# Download TTS and STT models (~400MB: Kokoro + Whisper)
blabberd --setup
```

Make sure `~/.local/bin` is in your PATH:
```bash
export PATH="$HOME/.local/bin:$PATH"
```

### Requirements

- macOS (Apple Silicon or Intel)
- Go 1.21+
- [Claude Code CLI](https://docs.anthropic.com/en/docs/claude-code)

## Usage

```bash
# Watch current directory
blabberd

# Watch a specific project
blabberd --dir /path/to/project

# Set a session goal
blabberd --goal "implement user authentication"

# Use opus for complex analysis
blabberd --deep-model opus

# Errors only, no chatter
blabberd --mode errors-only
```

### CLI Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--dir` | `.` | Directory to watch |
| `--mode` | `balanced` | Feedback mode: `errors-only`, `balanced`, `chatty` |
| `--model` | `sonnet` | Default LLM model |
| `--quick-model` | `haiku` | Model for file-change feedback (fast) |
| `--deep-model` | `sonnet` | Model for voice/clipboard/screenshots (thorough) |
| `--goal` | — | Session goal(s), comma-separated |
| `--session` | `default` | Session name for history |
| `--settle` | `2500` | Wait time after last file change (ms) |
| `--cooldown` | `8000` | Minimum time between spoken feedback (ms) |
| `--setup` | — | Download Kokoro TTS + Whisper STT models |
| `--debug` | `false` | Debug logging to `/tmp/blabberd-debug.log` |

### Project Configuration

Create a `.blabber.json` in your project root for per-project settings:

```json
{
  "language": "go",
  "framework": "gin",
  "description": "REST API for the billing service",
  "goals": ["migrate to v2 endpoints", "add rate limiting"],
  "intelligence": {
    "quick_model": "haiku",
    "deep_model": "sonnet"
  },
  "voice": {
    "speed": 1.3
  },
  "ignore_patterns": ["generated/", "vendor/"]
}
```

Config priority: defaults < `.blabber.json` < CLI flags.

### Feedback Modes

| Mode | Behavior |
|------|----------|
| `errors-only` | Speaks only when linters find errors. Silent otherwise. |
| `balanced` | Speaks on errors and when it detects questions or TODOs in your code. Default. |
| `chatty` | More frequent feedback, including positive observations about your changes. |

## Input Methods

### Voice (Push-to-Talk)

Hold **Right Option** to start recording. Speak your question, then release. Blabber transcribes locally with Whisper and sends your question to Claude along with:
- Your currently selected text (captured automatically)
- General clipboard contents (if relevant)
- Recent conversation history
- Project context

Requires macOS Accessibility permission (prompted on first use).

### Double-Copy

Copy text twice quickly (Cmd+C, Cmd+C within 1.5 seconds). Blabber analyzes whatever is on the clipboard:
- **Function names** — traces the call graph and explains what it does
- **Error messages** — explains the cause and suggests a fix
- **Code snippets** — explains the logic

### Triple-Copy (Voice Trigger)

Three quick copies (Cmd+C x3 within 2 seconds) starts voice recording — an alternative to the Right Option hotkey.

### Screenshots

Take a screenshot to clipboard:
- **Cmd+Ctrl+Shift+4** — select an area
- **Cmd+Ctrl+Shift+3** — full screen

Blabber detects the image and sends it to Claude for visual analysis.

## Streaming TTS

Blabber uses native Go bindings for sherpa-onnx with the Kokoro voice model. Audio playback starts within ~100ms — before generation finishes:

```
Traditional:  [Generate all audio......] → [Play audio......]
              ←────── 400ms ──────────→   ←──── 300ms ────→

Blabber:      [Gen] → [Play as it streams out...............]
              ←100ms→
```

If Kokoro models aren't installed, it falls back to macOS `say`.

## Supported Languages

**With built-in linting:**
- Go (`go build`, `go vet`)
- TypeScript / JavaScript (`tsc`, `eslint`)
- Python (`ruff`, `flake8`, `py_compile`)
- Elixir (`mix compile`)

**Watched file types:**
Go, JavaScript, TypeScript, Python, Elixir, Rust, Ruby, Java, Kotlin, C/C++, Swift, Solidity, JSON, YAML, TOML

## Uninstall

```bash
make uninstall
```

Removes the binary and downloaded models (`~/.local/share/kokoro`).

## License

MIT
