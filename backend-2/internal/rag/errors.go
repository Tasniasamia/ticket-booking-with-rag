package rag

import (
	"errors"
	"fmt"
	"time"
)

var (
	ErrDisabled     = errors.New("RAG is not enabled")
	ErrNotFound     = errors.New("document not found")
	ErrInvalidInput = errors.New("invalid input")
	ErrRateLimited  = errors.New("rate limit exceeded")
	ErrUpstream     = errors.New("AI provider request failed")
)

// UpstreamError carries safe, human-readable provider failure details.
// It never contains API keys or request headers.
type UpstreamError struct {
	Op         string
	StatusCode int
	Message    string
}

func (e *UpstreamError) Error() string {
	if e.StatusCode > 0 {
		return fmt.Sprintf("%s failed (HTTP %d): %s", e.Op, e.StatusCode, e.Message)
	}
	return fmt.Sprintf("%s failed: %s", e.Op, e.Message)
}

func (e *UpstreamError) Unwrap() error { return ErrUpstream }

type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("too many requests; retry in %d seconds", int(e.RetryAfter.Seconds()+0.5))
	}
	return "too many requests"
}

func (e *RateLimitError) Unwrap() error { return ErrRateLimited }

func invalidInput(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, fmt.Sprintf(format, args...))
}
