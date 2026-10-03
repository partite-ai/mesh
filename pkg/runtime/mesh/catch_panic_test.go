package mesh

import (
	"context"
	"errors"
	"testing"
)

func TestCatchPanicReturnsTheFailureToTheCaller(t *testing.T) {
	ctx := context.Background()

	if err := catchPanic(ctx, func() error { return nil }); err != nil {
		t.Fatalf("catchPanic(no panic) = %v, want nil", err)
	}

	want := errors.New("tool call failed")
	if err := catchPanic(ctx, func() error { return want }); !errors.Is(err, want) {
		t.Fatalf("catchPanic(error) = %v, want %v", err, want)
	}

	if err := catchPanic(ctx, func() error { panic(want) }); !errors.Is(err, want) {
		t.Fatalf("catchPanic(panic with error) = %v, want %v", err, want)
	}

	err := catchPanic(ctx, func() error { panic("reflect: nil type passed to Type.ConvertibleTo") })
	if err == nil || err.Error() != "recovered from panic: reflect: nil type passed to Type.ConvertibleTo" {
		t.Fatalf("catchPanic(panic with string) = %v, want the panic value in the message", err)
	}
}
