package graph

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"github.com/partite-ai/mesh/pkg/workspace"
)

// probeAccess is the workspace access a one-off tool call runs under.
//
// There is no conversation behind an operator calling a tool, and a particle bound
// to a conversation-scoped workspace needs one. A fresh id each time gives the call
// its own scope: it cannot read or disturb a real conversation's state, and it
// starts empty, which is what a trial run should do.
func probeAccess() (workspace.AccessContext, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return workspace.AccessContext{}, fmt.Errorf("failed to name the call's scope: %w", err)
	}
	return workspace.AccessContext{ConversationID: "probe-" + hex.EncodeToString(buf)}, nil
}
