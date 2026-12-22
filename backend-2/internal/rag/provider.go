package rag

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"ticketBooking/internal/config"
)

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatModel is the only dependency the RAG service has on an LLM vendor.
type ChatModel interface {
	Complete(ctx context.Context, messages []ChatMessage) (string, error)
	Model() string
}

// Embedder is the only dependency the RAG service has on an embedding vendor.
type Embedder interface {
	Embed(ctx context.Context, inputs []string) ([][]float32, error)
	Model() string
	Dimensions() int
}

type providerClient struct {
	provider string
	baseURL  string
	apiKey   string
	model    string
	appURL   string
	appName  string
	client   *http.Client
	retryGap time.Duration
}

func defaultBaseURL(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "openrouter":
		return "https://openrouter.ai/api/v1"
	case "openai":
		return "https://api.openai.com/v1"
	case "ollama":
		return "http://localhost:11434/v1"
	default:
		return ""
	}
}

func normalizeBaseURL(provider, baseURL string) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL(provider)
	}
	return baseURL
}

func validateProvider(name, provider, baseURL, apiKey, model string) error {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		return fmt.Errorf("%s provider is required", name)
	}
	if strings.TrimSpace(model) == "" {
		return fmt.Errorf("%s model is required", name)
	}
	if normalizeBaseURL(provider, baseURL) == "" {
		return fmt.Errorf("%s base URL is required for provider %q", name, provider)
	}
	if provider != "ollama" && strings.TrimSpace(apiKey) == "" {
		return fmt.Errorf("%s API key is required for provider %q", name, provider)
	}
	return nil
}

func newProviderClient(provider, baseURL, apiKey, model, appURL, appName string, timeout time.Duration) *providerClient {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &providerClient{
		provider: strings.ToLower(strings.TrimSpace(provider)),
		baseURL:  normalizeBaseURL(provider, baseURL),
		apiKey:   strings.TrimSpace(apiKey),
		model:    strings.TrimSpace(model),
		appURL:   strings.TrimSpace(appURL),
		appName:  strings.TrimSpace(appName),
		client:   &http.Client{Timeout: timeout},
		retryGap: 750 * time.Millisecond,
	}
}

func (p *providerClient) headers(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if p.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	if p.provider == "openrouter" {
		if p.appURL != "" {
			req.Header.Set("HTTP-Referer", p.appURL)
		}
		if p.appName != "" {
			req.Header.Set("X-Title", p.appName)
		}
	}
}

type providerErrorEnvelope struct {
	Error *struct {
		Message  string `json:"message"`
		Code     any    `json:"code"`
		Metadata *struct {
			Raw          string `json:"raw"`
			ProviderName string `json:"provider_name"`
		} `json:"metadata"`
	} `json:"error"`
}

func safeProviderMessage(status int, body []byte) string {
	var env providerErrorEnvelope
	if err := json.Unmarshal(body, &env); err == nil && env.Error != nil {
		msg := strings.TrimSpace(env.Error.Message)
		if env.Error.Metadata != nil && strings.TrimSpace(env.Error.Metadata.Raw) != "" {
			detail := strings.TrimSpace(env.Error.Metadata.Raw)
			if msg == "" {
				msg = detail
			} else if !strings.Contains(msg, detail) {
				msg += " — " + detail
			}
		}
		if msg != "" {
			return truncateRunes(msg, 400)
		}
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		return http.StatusText(status)
	}
	return truncateRunes(text, 400)
}

func retryableStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// postJSON sends a JSON request and decodes a JSON response. It retries only
// transient failures (429/5xx/network) and never logs or returns credentials.
func (p *providerClient) postJSON(ctx context.Context, op, path string, payload any, out any, maxBodyBytes int64) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode %s request: %w", op, err)
	}
	if maxBodyBytes <= 0 {
		maxBodyBytes = 4 << 20
	}

	const maxAttempts = 3
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+path, bytes.NewReader(body))
		if err != nil {
			return fmt.Errorf("build %s request: %w", op, err)
		}
		p.headers(req)

		resp, err := p.client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lastErr = &UpstreamError{Op: op, Message: "network error contacting provider"}
			if attempt < maxAttempts {
				if sleepErr := sleepContext(ctx, p.retryGap*time.Duration(attempt)); sleepErr != nil {
					return sleepErr
				}
				continue
			}
			return lastErr
		}

		respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lastErr = &UpstreamError{Op: op, StatusCode: resp.StatusCode, Message: "could not read provider response"}
			if attempt < maxAttempts {
				if sleepErr := sleepContext(ctx, p.retryGap*time.Duration(attempt)); sleepErr != nil {
					return sleepErr
				}
				continue
			}
			return lastErr
		}

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = &UpstreamError{Op: op, StatusCode: resp.StatusCode, Message: safeProviderMessage(resp.StatusCode, respBody)}
			if retryableStatus(resp.StatusCode) && attempt < maxAttempts {
				if sleepErr := sleepContext(ctx, p.retryGap*time.Duration(attempt)); sleepErr != nil {
					return sleepErr
				}
				continue
			}
			return lastErr
		}

		if err := json.Unmarshal(respBody, out); err != nil {
			return &UpstreamError{Op: op, StatusCode: resp.StatusCode, Message: "provider returned an invalid JSON response"}
		}
		return nil
	}
	return lastErr
}

type chatCompletionRequest struct {
	Model       string        `json:"model"`
	Messages    []ChatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
}

type chatCompletionResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Role      string `json:"role"`
			Content   string `json:"content"`
			Reasoning string `json:"reasoning"`
		} `json:"message"`
	} `json:"choices"`
}

type chatClient struct {
	*providerClient
	maxTokens int
}

func NewChatModel(cfg config.RagConfig) (ChatModel, error) {
	if err := validateProvider("LLM", cfg.LLMProvider, cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel); err != nil {
		return nil, err
	}
	maxTokens := cfg.LLMMaxTokens
	if maxTokens < 64 {
		maxTokens = 1200
	}
	return &chatClient{
		providerClient: newProviderClient(cfg.LLMProvider, cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel, cfg.AppURL, cfg.AppName, cfg.LLMTimeout),
		maxTokens:      maxTokens,
	}, nil
}

func (c *chatClient) Model() string { return c.model }

func (c *chatClient) Complete(ctx context.Context, messages []ChatMessage) (string, error) {
	payload := chatCompletionRequest{
		Model:       c.model,
		Messages:    messages,
		Temperature: 0.2,
		MaxTokens:   c.maxTokens,
	}
	var resp chatCompletionResponse
	if err := c.postJSON(ctx, "chat completion", "/chat/completions", payload, &resp, 2<<20); err != nil {
		return "", err
	}
	if len(resp.Choices) == 0 {
		return "", &UpstreamError{Op: "chat completion", Message: "provider returned no choices"}
	}
	choice := resp.Choices[0]
	content := strings.TrimSpace(choice.Message.Content)
	if content == "" {
		if choice.FinishReason == "length" {
			return "", &UpstreamError{Op: "chat completion", Message: "model returned an empty answer because the token limit was reached; increase RAG_LLM_MAX_TOKENS"}
		}
		return "", &UpstreamError{Op: "chat completion", Message: "model returned an empty answer"}
	}
	return content, nil
}

type embeddingRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type embeddingResponse struct {
	Data []struct {
		Object    string    `json:"object"`
		Index     int       `json:"index"`
		Embedding []float64 `json:"embedding"`
	} `json:"data"`
}

type embeddingClient struct {
	*providerClient
	dimensions int
	batchSize  int
}

func NewEmbedder(cfg config.RagConfig) (Embedder, error) {
	if err := validateProvider("embedding", cfg.EmbeddingProvider, cfg.EmbeddingBaseURL, cfg.EmbeddingAPIKey, cfg.EmbeddingModel); err != nil {
		return nil, err
	}
	if cfg.EmbeddingDimensions <= 0 {
		return nil, errors.New("embedding dimensions must be greater than zero")
	}
	return &embeddingClient{
		providerClient: newProviderClient(cfg.EmbeddingProvider, cfg.EmbeddingBaseURL, cfg.EmbeddingAPIKey, cfg.EmbeddingModel, cfg.AppURL, cfg.AppName, cfg.LLMTimeout),
		dimensions:     cfg.EmbeddingDimensions,
		batchSize:      32,
	}, nil
}

func (e *embeddingClient) Model() string   { return e.model }
func (e *embeddingClient) Dimensions() int { return e.dimensions }

func (e *embeddingClient) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	if len(inputs) == 0 {
		return nil, invalidInput("embedding input is empty")
	}
	result := make([][]float32, 0, len(inputs))
	for start := 0; start < len(inputs); start += e.batchSize {
		end := start + e.batchSize
		if end > len(inputs) {
			end = len(inputs)
		}
		batch := inputs[start:end]
		vectors, err := e.embedBatch(ctx, batch)
		if err != nil {
			return nil, err
		}
		result = append(result, vectors...)
	}
	return result, nil
}

func (e *embeddingClient) embedBatch(ctx context.Context, batch []string) ([][]float32, error) {
	payload := embeddingRequest{Model: e.model, Input: batch}
	var resp embeddingResponse
	if err := e.postJSON(ctx, "embedding", "/embeddings", payload, &resp, 16<<20); err != nil {
		return nil, err
	}
	if len(resp.Data) != len(batch) {
		return nil, &UpstreamError{Op: "embedding", Message: fmt.Sprintf("expected %d embeddings, got %d", len(batch), len(resp.Data))}
	}
	sort.SliceStable(resp.Data, func(i, j int) bool { return resp.Data[i].Index < resp.Data[j].Index })

	out := make([][]float32, len(batch))
	for _, item := range resp.Data {
		if item.Index < 0 || item.Index >= len(batch) {
			return nil, &UpstreamError{Op: "embedding", Message: "provider returned an out-of-range embedding index"}
		}
		if len(item.Embedding) != e.dimensions {
			return nil, &UpstreamError{Op: "embedding", Message: fmt.Sprintf("embedding dimension mismatch: expected %d, got %d (check RAG_EMBEDDING_MODEL and RAG_EMBEDDING_DIMENSIONS)", e.dimensions, len(item.Embedding))}
		}
		vec := make([]float32, len(item.Embedding))
		for j, v := range item.Embedding {
			vec[j] = float32(v)
		}
		out[item.Index] = vec
	}
	return out, nil
}
