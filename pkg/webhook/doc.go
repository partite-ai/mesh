// Package webhook runs webhook request handlers.
package webhook

//go:generate go run github.com/partite-ai/wacogo/cmd/wacogo-witgen generate -w partite:webhook/bindings-gen -o ./gen -p github.com/partite-ai/mesh/pkg/webhook/gen ./wit/
