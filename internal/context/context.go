package context

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ProjectContext holds a brief summary of the project for LLM context
type ProjectContext struct {
	RootPath    string    `json:"root_path"`
	Language    string    `json:"language"`
	Framework   string    `json:"framework,omitempty"`
	Structure   []string  `json:"structure"`
	KeyFiles    []string  `json:"key_files"`
	GeneratedAt time.Time `json:"generated_at"`
	Summary     string    `json:"summary"`
}

const maxAge = 24 * time.Hour

// DebugLogger is a function type for debug logging
type DebugLogger func(format string, args ...any)

// package-level debug logger (set via SetDebugLogger)
var debugLog DebugLogger = func(format string, args ...any) {} // no-op by default

// SetDebugLogger sets the debug logger for the context package
func SetDebugLogger(logger DebugLogger) {
	if logger != nil {
		debugLog = logger
	}
}

// GetOrCreate returns cached context or generates new one
func GetOrCreate(workDir string) (*ProjectContext, error) {
	debugLog("[context] GetOrCreate called for: %s", workDir)

	cacheDir := filepath.Join(os.Getenv("HOME"), ".config", "blabber", "cache")
	cacheKey := hashPath(workDir)
	cachePath := filepath.Join(cacheDir, cacheKey+".json")

	debugLog("[context] Cache path: %s", cachePath)

	// what does loadCache do
	if ctx, err := loadCache(cachePath); err == nil {
		age := time.Since(ctx.GeneratedAt)
		debugLog("[context] Found cached context (age: %v)", age)
		if age < maxAge {
			debugLog("[context] Using cached context")
			debugLog("[context]   Language: %s, Framework: %s", ctx.Language, ctx.Framework)
			debugLog("[context]   Structure: %v", ctx.Structure)
			debugLog("[context]   Key files: %v", ctx.KeyFiles)
			return ctx, nil
		}
		debugLog("[context] Cache expired, regenerating...")
	} else {
		debugLog("[context] No cache found: %v", err)
	}

	// Generate new context
	debugLog("[context] Generating new context...")
	ctx, err := Generate(workDir)
	if err != nil {
		debugLog("[context] Generation failed: %v", err)
		return nil, err
	}

	debugLog("[context] Generated context:")
	debugLog("[context]   Language: %s", ctx.Language)
	debugLog("[context]   Framework: %s", ctx.Framework)
	debugLog("[context]   Structure: %v", ctx.Structure)
	debugLog("[context]   Key files: %v", ctx.KeyFiles)

	// Save to cache
	if err := saveCache(cachePath, ctx); err != nil {
		debugLog("[context] Failed to save cache: %v", err)
		fmt.Fprintf(os.Stderr, "warning: failed to cache context: %v\n", err)
	} else {
		debugLog("[context] Saved to cache: %s", cachePath)
	}

	return ctx, nil
}

// Generate creates a new project context by scanning the directory
func Generate(workDir string) (*ProjectContext, error) {
	debugLog("[context] Generate: scanning %s", workDir)

	ctx := &ProjectContext{
		RootPath:    workDir,
		GeneratedAt: time.Now(),
	}

	// Detect language and framework
	debugLog("[context] Detecting stack...")
	ctx.Language, ctx.Framework = detectStack(workDir)
	debugLog("[context] Detected: %s / %s", ctx.Language, ctx.Framework)

	// Get directory structure (top 2 levels, max 20 entries)
	debugLog("[context] Scanning directory structure...")
	ctx.Structure = getStructure(workDir, 2, 20)
	debugLog("[context] Found %d directories", len(ctx.Structure))

	// Find key files
	debugLog("[context] Finding key files...")
	ctx.KeyFiles = findKeyFiles(workDir)
	debugLog("[context] Found %d key files", len(ctx.KeyFiles))

	// Override/supplement with .blabber.json if present
	if blabberCfg := LoadProjectConfig(workDir); blabberCfg != nil {
		debugLog("[context] Found .blabber.json, applying overrides")
		if blabberCfg.Language != "" {
			ctx.Language = blabberCfg.Language
		}
		if blabberCfg.Framework != "" {
			ctx.Framework = blabberCfg.Framework
		}
	}

	// Generate brief summary
	ctx.Summary = generateSummary(ctx)
	debugLog("[context] Summary: %s", ctx.Summary)

	return ctx, nil
}

// ForPrompt returns a compact string suitable for LLM context
func (c *ProjectContext) ForPrompt() string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("Project: %s (%s", filepath.Base(c.RootPath), c.Language))
	if c.Framework != "" {
		sb.WriteString(fmt.Sprintf("/%s", c.Framework))
	}
	sb.WriteString(")\n")

	if len(c.Structure) > 0 {
		sb.WriteString("Structure: ")
		sb.WriteString(strings.Join(c.Structure, ", "))
		sb.WriteString("\n")
	}

	if len(c.KeyFiles) > 0 {
		sb.WriteString("Key files: ")
		sb.WriteString(strings.Join(c.KeyFiles, ", "))
		sb.WriteString("\n")
	}

	return sb.String()
}

func detectStack(workDir string) (language, framework string) {
	// Check for language/framework indicators
	indicators := map[string]struct{ lang, fw string }{
		"package.json":     {"JavaScript/TypeScript", ""},
		"tsconfig.json":    {"TypeScript", ""},
		"go.mod":           {"Go", ""},
		"Cargo.toml":       {"Rust", ""},
		"requirements.txt": {"Python", ""},
		"pyproject.toml":   {"Python", ""},
		"Gemfile":          {"Ruby", ""},
		"mix.exs":          {"Elixir", ""},
		"pom.xml":          {"Java", "Maven"},
		"build.gradle":     {"Java", "Gradle"},
		"Package.swift":    {"Swift", ""},
	}

	// Framework-specific files
	frameworks := map[string]string{
		"next.config.js":   "Next.js",
		"next.config.ts":   "Next.js",
		"next.config.mjs":  "Next.js",
		"nuxt.config.js":   "Nuxt",
		"nuxt.config.ts":   "Nuxt",
		"vite.config.js":   "Vite",
		"vite.config.ts":   "Vite",
		"angular.json":     "Angular",
		"svelte.config.js": "Svelte",
		"remix.config.js":  "Remix",
		"astro.config.mjs": "Astro",
		"django":           "Django",
		"flask":            "Flask",
		"rails":            "Rails",
		"phoenix":          "Phoenix",
	}

	language = "Unknown"

	for file, info := range indicators {
		if _, err := os.Stat(filepath.Join(workDir, file)); err == nil {
			language = info.lang
			if info.fw != "" {
				framework = info.fw
			}
			break
		}
	}

	// Check for framework
	for file, fw := range frameworks {
		if _, err := os.Stat(filepath.Join(workDir, file)); err == nil {
			framework = fw
			break
		}
	}

	// Check package.json for framework hints
	if pkgData, err := os.ReadFile(filepath.Join(workDir, "package.json")); err == nil {
		pkgStr := string(pkgData)
		if strings.Contains(pkgStr, "\"next\"") {
			framework = "Next.js"
		} else if strings.Contains(pkgStr, "\"react\"") && framework == "" {
			framework = "React"
		} else if strings.Contains(pkgStr, "\"vue\"") {
			framework = "Vue"
		} else if strings.Contains(pkgStr, "\"svelte\"") {
			framework = "Svelte"
		}
	}

	return language, framework
}

func getStructure(workDir string, maxDepth, maxEntries int) []string {
	var dirs []string

	err := filepath.WalkDir(workDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		rel, _ := filepath.Rel(workDir, path)
		if rel == "." {
			return nil
		}

		// Skip hidden and common ignore dirs
		base := filepath.Base(path)
		if strings.HasPrefix(base, ".") ||
			base == "node_modules" ||
			base == "vendor" ||
			base == "__pycache__" ||
			base == "target" ||
			base == "dist" ||
			base == "build" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		// Check depth
		depth := strings.Count(rel, string(os.PathSeparator)) + 1
		if depth > maxDepth {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		// Only include directories
		if d.IsDir() && len(dirs) < maxEntries {
			dirs = append(dirs, rel+"/")
		}

		return nil
	})

	if err != nil {
		return nil
	}

	sort.Strings(dirs)
	return dirs
}

func findKeyFiles(workDir string) []string {
	keyFiles := []string{
		"README.md",
		"package.json",
		"go.mod",
		"Cargo.toml",
		"pyproject.toml",
		"requirements.txt",
		"Makefile",
		"Dockerfile",
		"docker-compose.yml",
		".env.example",
	}

	var found []string
	for _, f := range keyFiles {
		if _, err := os.Stat(filepath.Join(workDir, f)); err == nil {
			found = append(found, f)
		}
	}

	// Also check for main entry points
	entryPoints := []string{
		"main.go", "cmd/main.go",
		"main.py", "app.py",
		"index.js", "index.ts", "src/index.ts", "src/index.js",
		"main.rs", "src/main.rs",
		"lib.rs", "src/lib.rs",
	}

	for _, f := range entryPoints {
		if _, err := os.Stat(filepath.Join(workDir, f)); err == nil {
			found = append(found, f)
			break // Only add one entry point
		}
	}

	return found
}

// how could we improve this summary generation
func generateSummary(ctx *ProjectContext) string {
	parts := []string{ctx.Language}
	if ctx.Framework != "" {
		parts = append(parts, ctx.Framework)
	}
	parts = append(parts, "project")

	return strings.Join(parts, " ")
}

func hashPath(path string) string {
	// Simple hash for cache key - just use base64 of path
	// In production, use proper hash
	clean := strings.ReplaceAll(path, "/", "_")
	clean = strings.ReplaceAll(clean, ":", "_")
	if len(clean) > 50 {
		clean = clean[len(clean)-50:]
	}
	return clean
}

func loadCache(path string) (*ProjectContext, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var ctx ProjectContext
	if err := json.Unmarshal(data, &ctx); err != nil {
		return nil, err
	}

	return &ctx, nil
}

func saveCache(path string, ctx *ProjectContext) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(ctx, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(path, data, 0644)
}

// Invalidate removes the cached context for a directory
func Invalidate(workDir string) error {
	cacheDir := filepath.Join(os.Getenv("HOME"), ".config", "blabber", "cache")
	cacheKey := hashPath(workDir)
	cachePath := filepath.Join(cacheDir, cacheKey+".json")
	return os.Remove(cachePath)
}

// GetWorkDir tries to determine the current working directory from various sources
func GetWorkDir() string {
	// Try git root first
	if out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}

	// Fall back to current directory
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}

	return ""
}
