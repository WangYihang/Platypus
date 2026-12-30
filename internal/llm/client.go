// Package llm asks a Chat Completions endpoint in the shape of OpenAI, which
// most providers and local servers offer, for a summary of a recording. It is
// best effort: call it in a goroutine and log a failure, a recording must not
// wait for it.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Default endpoint + model. Operators override via env vars (see
// FromEnv). The OpenAI defaults are picked because they're the
// canonical "OpenAI-style" — anyone who has any OpenAI-style key
// will succeed without configuration. Operators on Anthropic /
// OpenRouter etc. set base + model explicitly.
const (
	DefaultBaseURL = "https://api.openai.com/v1"
	DefaultModel   = "gpt-6-luna"

	// 5 s is enough for a one-line summary on any sane provider —
	// gpt-6-luna (reasoning off) and Haiku both round-trip in ~1-2 s.
	// Past 5 s we give up rather than block the goroutine forever.
	DefaultTimeout = 5 * time.Second
)

// Client talks to one OpenAI-compatible endpoint with one model.
// Construct via New or FromEnv; Summarise is the only call site.
type Client struct {
	baseURL string
	apiKey  string
	model   string
	http    *http.Client
}

// New builds a Client. apiKey must be non-empty (callers should
// short-circuit when it is — there's no point dialling without
// auth). baseURL and model default to the OpenAI canonical values
// when blank.
func New(baseURL, apiKey, model string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if model == "" {
		model = DefaultModel
	}
	// Trim a trailing slash so the join below produces a clean URL
	// regardless of how the operator specifies the env var.
	baseURL = strings.TrimRight(baseURL, "/")
	return &Client{
		baseURL: baseURL,
		apiKey:  apiKey,
		model:   model,
		http:    &http.Client{Timeout: DefaultTimeout},
	}
}

// Available reports whether the client has the credentials it
// needs to make a call. Callers use this to skip the goroutine
// entirely when the operator hasn't configured an API key, which
// avoids logging a failure on every Finish.
func (c *Client) Available() bool {
	return c != nil && c.apiKey != ""
}

// Summarise asks the model for a one-line description of terminalText, which
// must already be extracted and redacted.
func (c *Client) Summarise(ctx context.Context, terminalText string) (string, error) {
	if !c.Available() {
		return "", errors.New("llm: API key not configured")
	}
	if strings.TrimSpace(terminalText) == "" {
		// Nothing to summarise — don't waste tokens.
		return "", nil
	}

	chatReq := chatRequest{
		Model:       c.model,
		MaxTokens:   80,
		Temperature: 0.2,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: terminalText},
		},
	}
	if c.model == DefaultModel {
		// gpt-6-luna rejects max_tokens and, unless reasoning is off, a
		// non-default temperature on Chat Completions. A one-line summary
		// does not need reasoning.
		chatReq.MaxCompletionTokens, chatReq.MaxTokens = chatReq.MaxTokens, 0
		chatReq.ReasoningEffort = "none"
	}
	body, err := json.Marshal(chatReq)
	if err != nil {
		return "", fmt.Errorf("llm: marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("llm: new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("llm: http: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode/100 != 2 {
		// Read up to 512 bytes so we have something useful in the
		// log without dumping a multi-MB error page.
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("llm: status %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}

	var parsed chatResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", fmt.Errorf("llm: decode: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("llm: empty choices")
	}
	out := strings.TrimSpace(parsed.Choices[0].Message.Content)
	if out == "" {
		return "", errors.New("llm: empty content")
	}
	return out, nil
}

// systemPrompt nudges the model to stay in the one-line shape we
// want for the card UI. Past tense + no first-person framing reads
// best in a list of mixed sessions.
const systemPrompt = "You summarise a terminal session for a fleet-management dashboard. " +
	"Reply with ONE sentence (≤25 words), past tense, focused on what the operator did " +
	"and any visible result. No markdown, no quotes, no \"the user\" / \"I\" framing."

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
	Temperature float64       `json:"temperature,omitempty"`
	// Only sent for DefaultModel; other OpenAI-compatible endpoints get
	// the same request as before.
	MaxCompletionTokens int    `json:"max_completion_tokens,omitempty"`
	ReasoningEffort     string `json:"reasoning_effort,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
}
