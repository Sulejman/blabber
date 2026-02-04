package watcher

import (
	"path/filepath"
	"strings"
)

// Filter determines which files/directories to watch
type Filter struct {
	ignorePatterns  []string
	watchExtensions map[string]bool
}

// NewFilter creates a new file filter
func NewFilter(ignorePatterns, watchExtensions []string) *Filter {
	extMap := make(map[string]bool)
	for _, ext := range watchExtensions {
		// Normalize extensions to include dot
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		extMap[ext] = true
	}
	return &Filter{
		ignorePatterns:  ignorePatterns,
		watchExtensions: extMap,
	}
}

// ShouldIgnore returns true if the file should be ignored
func (f *Filter) ShouldIgnore(path string) bool {
	// Check ignore patterns in path
	for _, pattern := range f.ignorePatterns {
		if strings.Contains(path, pattern) {
			return true
		}
	}

	// Check extension whitelist (if extensions are specified)
	if len(f.watchExtensions) > 0 {
		ext := filepath.Ext(path)
		if ext == "" || !f.watchExtensions[ext] {
			return true
		}
	}

	return false
}

// ShouldIgnoreDir returns true if the directory should be ignored
func (f *Filter) ShouldIgnoreDir(path string) bool {
	base := filepath.Base(path)

	// Always ignore hidden directories (except root)
	if strings.HasPrefix(base, ".") && base != "." {
		return true
	}

	// Check ignore patterns
	for _, pattern := range f.ignorePatterns {
		if base == pattern {
			return true
		}
	}

	return false
}

// DefaultIgnorePatterns returns common patterns to ignore
func DefaultIgnorePatterns() []string {
	return []string{
		"node_modules",
		".git",
		"dist",
		"build",
		".next",
		"__pycache__",
		".pyc",
		"vendor",
		"target",
		"_build",
		"deps",
		".elixir_ls",
		".lock",
		"package-lock.json",
		"yarn.lock",
		"go.sum",
		"mix.lock",
	}
}

// DefaultWatchExtensions returns common code file extensions
func DefaultWatchExtensions() []string {
	return []string{
		// Go
		".go",
		// JavaScript/TypeScript
		".js", ".ts", ".jsx", ".tsx", ".mjs", ".cjs",
		// Python
		".py",
		// Elixir
		".ex", ".exs",
		// Rust
		".rs",
		// Ruby
		".rb",
		// Java/Kotlin
		".java", ".kt",
		// C/C++
		".c", ".cpp", ".h", ".hpp",
		// Swift
		".swift",
		// Solidity
		".sol",
		// Other
		".json", ".yaml", ".yml", ".toml",
	}
}
