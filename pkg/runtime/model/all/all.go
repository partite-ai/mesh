// Package all registers every model provider. A binary imports it for its
// side effect.
package all

import (
	_ "github.com/partite-ai/mesh/pkg/runtime/model/anthropic"
	_ "github.com/partite-ai/mesh/pkg/runtime/model/bedrock"
	_ "github.com/partite-ai/mesh/pkg/runtime/model/cerebras"
	_ "github.com/partite-ai/mesh/pkg/runtime/model/fireworks"
	_ "github.com/partite-ai/mesh/pkg/runtime/model/google"
	_ "github.com/partite-ai/mesh/pkg/runtime/model/openai"
	_ "github.com/partite-ai/mesh/pkg/runtime/model/openaicompatible"
)
