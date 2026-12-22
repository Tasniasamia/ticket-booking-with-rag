package rag

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ticketBooking/internal/config"
)

func TestChatClientComplete(t *testing.T) {
	var gotAuth, gotReferer, gotTitle, gotModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		gotReferer = r.Header.Get("HTTP-Referer")
		gotTitle = r.Header.Get("X-Title")
		var payload chatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		gotModel = payload.Model
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"test-model","choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"  Hello from model  "}}]}`))
	}))
	defer srv.Close()

	model, err := NewChatModel(config.RagConfig{
		LLMProvider: "openrouter", LLMBaseURL: srv.URL, LLMAPIKey: "test-key", LLMModel: "test-model",
		LLMMaxTokens: 256, LLMTimeout: 5 * time.Second, AppURL: "https://app.example", AppName: "TestApp",
	})
	if err != nil {
		t.Fatalf("NewChatModel: %v", err)
	}
	answer, err := model.Complete(context.Background(), []ChatMessage{{Role: "user", Content: "hi"}})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if answer != "Hello from model" {
		t.Fatalf("unexpected answer %q", answer)
	}
	if gotAuth != "Bearer test-key" || gotReferer != "https://app.example" || gotTitle != "TestApp" || gotModel != "test-model" {
		t.Fatalf("unexpected headers/model: auth=%q referer=%q title=%q model=%q", gotAuth, gotReferer, gotTitle, gotModel)
	}
}

func TestChatClientRetriesTransientError(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"rate limited"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"OK"}}]}`))
	}))
	defer srv.Close()

	model, err := NewChatModel(config.RagConfig{
		LLMProvider: "openrouter", LLMBaseURL: srv.URL, LLMAPIKey: "test-key", LLMModel: "test-model", LLMTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewChatModel: %v", err)
	}
	model.(*chatClient).retryGap = time.Millisecond
	answer, err := model.Complete(context.Background(), []ChatMessage{{Role: "user", Content: "hi"}})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if answer != "OK" || atomic.LoadInt32(&attempts) != 2 {
		t.Fatalf("expected success after one retry, answer=%q attempts=%d", answer, attempts)
	}
}

func TestChatClientProviderErrorIsSafe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"Provider returned error","code":400,"metadata":{"raw":"{\"detail\":\"DEGRADED function cannot be invoked\"}"}}}`))
	}))
	defer srv.Close()

	model, err := NewChatModel(config.RagConfig{
		LLMProvider: "openrouter", LLMBaseURL: srv.URL, LLMAPIKey: "super-secret-key", LLMModel: "test-model", LLMTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewChatModel: %v", err)
	}
	_, err = model.Complete(context.Background(), []ChatMessage{{Role: "user", Content: "hi"}})
	if !errors.Is(err, ErrUpstream) {
		t.Fatalf("expected ErrUpstream, got %v", err)
	}
	if !strings.Contains(err.Error(), "DEGRADED") || strings.Contains(err.Error(), "super-secret-key") {
		t.Fatalf("error should include provider detail but never the key: %v", err)
	}
}

func TestEmbeddingClientBatchesAndSorts(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		atomic.AddInt32(&calls, 1)
		var payload embeddingRequest
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		data := make([]map[string]any, 0, len(payload.Input))
		for i := len(payload.Input) - 1; i >= 0; i-- {
			data = append(data, map[string]any{"object": "embedding", "index": i, "embedding": []float64{float64(i + 1), 0, 0}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data, "model": "embed-model"})
	}))
	defer srv.Close()

	embedder, err := NewEmbedder(config.RagConfig{
		EmbeddingProvider: "openrouter", EmbeddingBaseURL: srv.URL, EmbeddingAPIKey: "test-key",
		EmbeddingModel: "embed-model", EmbeddingDimensions: 3, LLMTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewEmbedder: %v", err)
	}
	embedder.(*embeddingClient).batchSize = 2
	vectors, err := embedder.Embed(context.Background(), []string{"a", "b", "c"})
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("expected 2 batched calls, got %d", calls)
	}
	if len(vectors) != 3 {
		t.Fatalf("expected 3 vectors, got %d", len(vectors))
	}
	// Each batch is [a,b] and [c]; index 0 of the first batch must come first.
	if vectors[0][0] != 1 || vectors[1][0] != 2 || vectors[2][0] != 1 {
		t.Fatalf("unexpected vector order: %v", vectors)
	}
}

func TestEmbeddingClientDimensionMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[0.1,0.2]}]}`))
	}))
	defer srv.Close()

	embedder, err := NewEmbedder(config.RagConfig{
		EmbeddingProvider: "openrouter", EmbeddingBaseURL: srv.URL, EmbeddingAPIKey: "test-key",
		EmbeddingModel: "embed-model", EmbeddingDimensions: 3, LLMTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewEmbedder: %v", err)
	}
	_, err = embedder.Embed(context.Background(), []string{"a"})
	if !errors.Is(err, ErrUpstream) || !strings.Contains(err.Error(), "dimension mismatch") {
		t.Fatalf("expected dimension mismatch upstream error, got %v", err)
	}
}

func TestProviderConfigValidation(t *testing.T) {
	if _, err := NewChatModel(config.RagConfig{LLMProvider: "openrouter", LLMModel: "m"}); err == nil {
		t.Fatal("expected missing key/base URL error")
	}
	if _, err := NewEmbedder(config.RagConfig{EmbeddingProvider: "openrouter", EmbeddingModel: "m", EmbeddingAPIKey: "k", EmbeddingDimensions: 0}); err == nil {
		t.Fatal("expected zero dimensions error")
	}
	if _, err := NewChatModel(config.RagConfig{LLMProvider: "ollama", LLMBaseURL: "http://localhost:11434/v1", LLMModel: "llama"}); err != nil {
		t.Fatalf("ollama should not require an API key: %v", err)
	}
}

func TestFormatVectorAndCosine(t *testing.T) {
	if got := formatVector([]float32{0.5, -1, 2}); got != "[0.5,-1,2]" {
		t.Fatalf("formatVector = %q", got)
	}
	if s := cosineSimilarity([]float32{1, 0}, []float32{1, 0}); s < 0.9999 {
		t.Fatalf("identical vectors should have cosine 1, got %v", s)
	}
	if s := cosineSimilarity([]float32{1, 0}, []float32{0, 1}); s > 0.0001 || s < -0.0001 {
		t.Fatalf("orthogonal vectors should have cosine 0, got %v", s)
	}
	if s := cosineSimilarity([]float32{0, 0}, []float32{1, 0}); s != 0 {
		t.Fatalf("zero vector should produce 0, got %v", s)
	}
}
