package errors

import (
	"context"
	"crypto/rand"
	"fmt"

	"github.com/partite-ai/mesh/pkg/log"
)

func AsT[T error](err error) (T, bool) {
	var target T
	if As(err, &target) {
		return target, true
	}

	return target, false
}

func ErrorID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("failed to generate unique ID: %v", err))
	}

	return fmt.Sprintf("err-%x", b[:])
}

func CreateOpaqueErrorMessage(ctx context.Context, err error, msg string) string {
	errorID := ErrorID()
	log.Error(ctx, "created opaque error message", "originalError", err, "errorID", errorID)
	return fmt.Sprintf("%s [%s]", msg, errorID)
}
