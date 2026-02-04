package intelligence

import (
	"context"
	"time"
)

// CallWithRetry calls Claude with exponential backoff retry using the default model.
// Respects context cancellation and does not retry on context errors.
func (a *Analyzer) CallWithRetry(ctx context.Context, prompt string, maxRetries int) (string, error) {
	return a.callWithRetry(ctx, prompt, "", maxRetries)
}

// CallQuickWithRetry calls Claude with the quick model and exponential backoff retry.
func (a *Analyzer) CallQuickWithRetry(ctx context.Context, prompt string, maxRetries int) (string, error) {
	return a.callWithRetry(ctx, prompt, a.config.ResolveQuickModel(), maxRetries)
}

// CallDeepWithRetry calls Claude with the deep model and exponential backoff retry.
func (a *Analyzer) CallDeepWithRetry(ctx context.Context, prompt string, maxRetries int) (string, error) {
	return a.callWithRetry(ctx, prompt, a.config.ResolveDeepModel(), maxRetries)
}

func (a *Analyzer) callWithRetry(ctx context.Context, prompt, model string, maxRetries int) (string, error) {
	var lastErr error

	for attempt := 0; attempt <= maxRetries; attempt++ {
		// Check context before each attempt
		if ctx.Err() != nil {
			return "", ctx.Err()
		}

		response, err := a.callClaude(ctx, prompt, model)
		if err == nil {
			return response, nil
		}

		lastErr = err

		// Don't retry on context cancellation/deadline
		if ctx.Err() != nil {
			return "", ctx.Err()
		}

		// Don't retry on last attempt
		if attempt >= maxRetries {
			break
		}

		// Exponential backoff: 500ms, 1s, 2s, ...
		backoff := time.Duration(500<<uint(attempt)) * time.Millisecond
		a.debugLog("Retry %d/%d after %v (error: %v)", attempt+1, maxRetries, backoff, err)

		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(backoff):
		}
	}

	return "", lastErr
}
