package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

// Client wraps Claude API interactions
type Client struct {
	apiKey     string
	httpClient *http.Client
	baseURL    string
	cache      *Cache
	config     *Config
}

// Config holds LLM configuration
type Config struct {
	APIKey       string        `json:"api_key"`
	DefaultModel string        `json:"default_model"` // For instant feedback
	AsyncModel   string        `json:"async_model"`   // For deeper analysis
	DeepModel    string        `json:"deep_model"`    // For complex suggestions
	MaxTokens    int           `json:"max_tokens"`
	CacheTTL     time.Duration `json:"cache_ttl"`
	RateLimitRPM int           `json:"rate_limit_rpm"`
}

// DefaultConfig returns sensible defaults
func DefaultConfig() *Config {
	return &Config{
		DefaultModel: "claude-3-haiku-20240307",
		AsyncModel:   "claude-sonnet-4-20250514",
		DeepModel:    "claude-opus-4-20250514",
		MaxTokens:    200,
		CacheTTL:     5 * time.Minute,
		RateLimitRPM: 10,
	}
}

// NewClient creates a Claude API client
func NewClient(cfg *Config) *Client {
	if cfg == nil {
		cfg = DefaultConfig()
	}

	apiKey := cfg.APIKey
	if apiKey == "" {
		apiKey = os.Getenv("ANTHROPIC_API_KEY")
	}

	return &Client{
		apiKey: apiKey,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		baseURL: "https://api.anthropic.com/v1",
		cache:   NewCache(cfg.CacheTTL),
		config:  cfg,
	}
}

// Available returns true if API key is configured
func (c *Client) Available() bool {
	return c.apiKey != ""
}

// ModelTier represents different model tiers for different use cases
type ModelTier int

const (
	TierInstant ModelTier = iota // Haiku - for instant feedback
	TierAsync                    // Sonnet - for deeper analysis
	TierDeep                     // Opus - for complex suggestions
)

// AnalysisRequest contains code context for analysis
type AnalysisRequest struct {
	FilePath string
	Content  []byte
	Language string
	Issues   []IssueInfo
	Tier     ModelTier
}

// IssueInfo is a simplified issue for LLM context
type IssueInfo struct {
	Line    int
	Message string
}

// AnalysisResponse contains LLM suggestions
type AnalysisResponse struct {
	Suggestion string
	Model      string
}

// Analyze sends code for contextual analysis
func (c *Client) Analyze(ctx context.Context, req AnalysisRequest) (*AnalysisResponse, error) {
	if !c.Available() {
		return nil, ErrNoAPIKey
	}

	// Check cache first
	cacheKey := req.cacheKey()
	if cached := c.cache.Get(cacheKey); cached != nil {
		return cached, nil
	}

	// Select model based on tier
	model := c.selectModel(req.Tier)

	// Build prompt
	prompt := BuildPrompt(req)

	// Make API request
	response, err := c.callAPI(ctx, model, prompt)
	if err != nil {
		return nil, err
	}

	result := &AnalysisResponse{
		Suggestion: response,
		Model:      model,
	}

	// Cache the response
	c.cache.Set(cacheKey, result)

	return result, nil
}

func (c *Client) selectModel(tier ModelTier) string {
	switch tier {
	case TierInstant:
		return c.config.DefaultModel
	case TierAsync:
		return c.config.AsyncModel
	case TierDeep:
		return c.config.DeepModel
	default:
		return c.config.DefaultModel
	}
}

func (c *Client) callAPI(ctx context.Context, model, prompt string) (string, error) {
	body := map[string]interface{}{
		"model":      model,
		"max_tokens": c.config.MaxTokens,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"system": systemPrompt,
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/messages", bytes.NewReader(jsonBody))
	if err != nil {
		return "", err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("API error %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var result struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", err
	}

	if len(result.Content) == 0 {
		return "", fmt.Errorf("empty response from API")
	}

	return result.Content[0].Text, nil
}

func (req AnalysisRequest) cacheKey() string {
	// Simple cache key based on file content hash
	h := 0
	for _, b := range req.Content {
		h = h*31 + int(b)
	}
	return fmt.Sprintf("%s:%d:%d", req.FilePath, h, len(req.Issues))
}

const systemPrompt = `You are a helpful coding assistant providing brief voice feedback.
Your output will be spoken aloud, so:
- Keep responses to 1-2 sentences maximum
- Use simple, clear language
- Focus on the most important issue
- Be direct and actionable
- Avoid technical jargon when possible
- If there's an error, explain what's wrong simply
- If code looks good, just say so briefly`

// ErrNoAPIKey is returned when no API key is configured
var ErrNoAPIKey = fmt.Errorf("no API key configured")
