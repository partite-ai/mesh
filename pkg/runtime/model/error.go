package model

import (
	"errors"
	"time"
)

// ErrOutputTokenLimit means the model stopped at its output token limit
// before it finished the answer.
var ErrOutputTokenLimit = errors.New("the model reached its output token limit")

type ModelError interface {
	error

	IsTransient() bool
}

type RetryableModelError interface {
	ModelError

	RetryAt() time.Time
}

type ProviderError struct {
	underlying error
}

func NewProviderError(underlying error) *ProviderError {
	return &ProviderError{
		underlying: underlying,
	}
}

func (e *ProviderError) Unwrap() error {
	return e.underlying
}

func (e *ProviderError) Error() string {
	return e.underlying.Error()
}

func (e *ProviderError) IsTransient() bool {
	return true
}

type RateLimitError struct {
	underlying error
	retryAt    time.Time
}

func NewRateLimitError(underlying error, retryAt time.Time) *RateLimitError {
	return &RateLimitError{
		underlying: underlying,
		retryAt:    retryAt,
	}
}

func (e *RateLimitError) Unwrap() error {
	return e.underlying
}

func (e *RateLimitError) Error() string {
	return e.underlying.Error()
}

func (e *RateLimitError) IsTransient() bool {
	return true
}

func (e *RateLimitError) RetryAt() time.Time {
	return e.retryAt
}
