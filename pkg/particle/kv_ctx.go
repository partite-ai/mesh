package particle

import (
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

// KVScope describes how a particle's KV store is namespaced for a single tool
// call. Passed to KVStoreFactory.Scoped at NewParticle setup; the resulting
// kv.Store carries the namespace internally so there's no per-call ctx
// plumbing.
type KVScope struct {
	Scope               configuration.ParticleKVScope
	ConversationID      string // conversation.Conversation.ID(); required when Scope == ParticleKVScopeConversation
	InstalledParticleID ID     // identity of the installed particle (opaque to the runtime)
}

// Namespace formats the scope into the row-prefix string the conversation
// particle_kv table uses.
func (s KVScope) Namespace() (string, error) {
	switch s.Scope {
	case configuration.ParticleKVScopeGlobal:
		return fmt.Sprintf("g/%s", s.InstalledParticleID), nil
	case configuration.ParticleKVScopeConversation:
		if s.ConversationID == "" {
			return "", fmt.Errorf("particle kv: conversation-scoped namespace requires ConversationID")
		}
		return fmt.Sprintf("c/%s/%s", s.ConversationID, s.InstalledParticleID), nil
	default:
		return "", fmt.Errorf("particle kv: unknown scope %d", s.Scope)
	}
}
