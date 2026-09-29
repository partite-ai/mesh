package errors_test

import (
	stderrors "errors"
	"fmt"
	"testing"

	"github.com/partite-ai/mesh/pkg/errors"
)

type probeError struct{ detail string }

func (e *probeError) Error() string { return "probe: " + e.detail }

var sentinel = stderrors.New("sentinel")

// Attaching a human-readable message must not hide what the error is, or a
// caller has to invent its own way to ask.
func TestWithMessagePreservesIdentity(t *testing.T) {
	wrapped := errors.WithMessage(fmt.Errorf("context: %w", sentinel), "Something went wrong.")

	if !errors.Is(wrapped, sentinel) {
		t.Error("errors.Is cannot see through WithMessage")
	}

	var probe *probeError
	withTyped := errors.WithMessage(fmt.Errorf("context: %w", &probeError{detail: "detail"}), "Something went wrong.")
	if !errors.As(withTyped, &probe) {
		t.Fatal("errors.As cannot see through WithMessage")
	}
	if probe.detail != "detail" {
		t.Errorf("recovered the wrong error: %+v", probe)
	}

	// The message is still reachable.
	withMessage, ok := errors.AsT[errors.ErrorWithMessage](wrapped)
	if !ok || withMessage.ErrorMessage() != "Something went wrong." {
		t.Error("the human-readable message was lost")
	}
}

func TestEnhancedPreservesIdentity(t *testing.T) {
	enhanced := errors.Enhanced(fmt.Errorf("context: %w", sentinel)).WithUserMessage("Something went wrong.")

	if !errors.Is(enhanced, sentinel) {
		t.Error("errors.Is cannot see through Enhanced")
	}

	var probe *probeError
	withTyped := errors.Enhanced(fmt.Errorf("context: %w", &probeError{detail: "detail"})).WithUserMessage("msg")
	if !errors.As(withTyped, &probe) {
		t.Error("errors.As cannot see through Enhanced")
	}

	withMessage, ok := errors.AsT[errors.ErrorWithMessage](enhanced)
	if !ok || withMessage.ErrorMessage() != "Something went wrong." {
		t.Error("the user message was lost")
	}
}
