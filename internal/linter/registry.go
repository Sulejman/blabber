package linter

import (
	"context"
	"sync"
	"time"
)

// Registry manages available linters
type Registry struct {
	linters []Linter
	mu      sync.RWMutex
}

// NewRegistry creates a registry with default linters
func NewRegistry() *Registry {
	r := &Registry{
		linters: make([]Linter, 0),
	}

	// Register built-in linters (only if available)
	r.TryRegister(NewGoLinter())
	r.TryRegister(NewTypeScriptLinter())
	r.TryRegister(NewPythonLinter())
	r.TryRegister(NewElixirLinter())

	return r
}

// Register adds a linter to the registry
func (r *Registry) Register(l Linter) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.linters = append(r.linters, l)
}

// TryRegister adds a linter only if it's available
func (r *Registry) TryRegister(l Linter) bool {
	if l.Available() {
		r.Register(l)
		return true
	}
	return false
}

// AvailableLinters returns names of registered linters
func (r *Registry) AvailableLinters() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	names := make([]string, len(r.linters))
	for i, l := range r.linters {
		names[i] = l.Name()
	}
	return names
}

// Analyze runs all applicable linters for a file
func (r *Registry) Analyze(ctx context.Context, filePath string, content []byte) []Result {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var results []Result

	for _, linter := range r.linters {
		if !linter.Supports(filePath) {
			continue
		}

		start := time.Now()
		issues, err := linter.Analyze(ctx, filePath, content)

		result := Result{
			FilePath:   filePath,
			Duration:   time.Since(start),
			LinterName: linter.Name(),
		}

		if err != nil {
			result.Error = err
		} else {
			result.Issues = issues
		}

		results = append(results, result)
	}

	return results
}

// AnalyzeAsync runs linters concurrently and returns results via channel
func (r *Registry) AnalyzeAsync(ctx context.Context, filePath string, content []byte) <-chan Result {
	results := make(chan Result)

	go func() {
		defer close(results)

		r.mu.RLock()
		linters := make([]Linter, len(r.linters))
		copy(linters, r.linters)
		r.mu.RUnlock()

		var wg sync.WaitGroup

		for _, linter := range linters {
			if !linter.Supports(filePath) {
				continue
			}

			wg.Add(1)
			go func(l Linter) {
				defer wg.Done()

				start := time.Now()
				issues, err := l.Analyze(ctx, filePath, content)

				result := Result{
					FilePath:   filePath,
					Duration:   time.Since(start),
					LinterName: l.Name(),
				}

				if err != nil {
					result.Error = err
				} else {
					result.Issues = issues
				}

				select {
				case results <- result:
				case <-ctx.Done():
				}
			}(linter)
		}

		wg.Wait()
	}()

	return results
}
