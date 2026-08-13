package particle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
	prt "github.com/partite-ai/particles/runtime"
)

// URLScheme is the URL scheme used by particle tools.
//
// Tool URLs look like: `particle://{installed_particle_id}/{tool_name}?kvScope={GLOBAL|CONVERSATION}`.
const URLScheme = "particle"

// ToolExecutor handles tool requests on the particle:// scheme. It resolves
// the active version for the installed particle, constructs a fresh
// *runtime.Particle, threads the KV scope through ctx, and invokes the tool.
type ToolExecutor struct {
	svc *Service
}

func NewToolExecutor(svc *Service) *ToolExecutor {
	return &ToolExecutor{svc: svc}
}

// HandleToolRequest implements externaltool.ToolExecutor.
func (e *ToolExecutor) HandleToolRequest(ctx context.Context, req *externaltool.CallRequest) error {
	if req.ToolURL == nil || req.ToolURL.Scheme != URLScheme {
		return fmt.Errorf("particle executor: unexpected scheme %q", schemeOrEmpty(req.ToolURL))
	}

	installedID, err := installedIDFromURL(req.ToolURL)
	if err != nil {
		return fmt.Errorf("particle executor: %w", err)
	}
	if len(req.ToolURL.Path) < 2 {
		return fmt.Errorf("particle executor: missing tool name in %s", req.ToolURL)
	}
	toolName := req.ToolURL.Path[1:] // drop leading "/"

	kvScope, err := parseKVScopeFromURL(req.ToolURL)
	if err != nil {
		return fmt.Errorf("particle executor: %w", err)
	}

	loaded, err := e.svc.loader.Load(ctx, installedID)
	if err != nil {
		return fmt.Errorf("particle executor: load particle: %w", err)
	}
	if loaded == nil {
		return e.replyError(req, "installed particle not found")
	}
	if loaded.Manifest == nil {
		return fmt.Errorf("particle executor: loader returned nil manifest for %s", installedID)
	}
	fsys := loaded.FS

	// The runtime resolves each credential name on-demand at HTTP-policy
	// time via Store.ConfiguredMethod(name) — no pre-selected method needs
	// to be threaded through NewParticle.
	credStore := e.svc.credFactory.Scoped(installedID)

	conversationID := ""
	if req.Conversation != nil {
		conversationID = req.Conversation.ID()
	}
	kvStore, err := e.svc.kvFactory.Scoped(KVScope{
		Scope:               kvScope,
		ConversationID:      conversationID,
		InstalledParticleID: installedID,
	})
	if err != nil {
		return fmt.Errorf("particle executor: scope kv store: %w", err)
	}

	p, err := e.svc.rt.NewParticle(ctx, fsys, credStore, kvStore, prt.WithLog(forwardParticleLog))
	if err != nil {
		return fmt.Errorf("particle executor: NewParticle: %w", err)
	}
	defer p.Close(ctx)

	argsJSON, err := json.Marshal(req.Input)
	if err != nil {
		return fmt.Errorf("particle executor: marshal input: %w", err)
	}

	var callOpts []prt.CallOption
	if e.svc.toolCallTimeout > 0 {
		// CPU budget meters wasm-side execution only; time spent in host
		// calls (HTTP, KV, OAuth refresh) is paused out. With the engine
		// built with CloseOnContextDone, a pure-wasm tight loop is
		// halted mid-instruction when the budget trips.
		callOpts = append(callOpts, prt.WithCPUBudget(e.svc.toolCallTimeout))
	}

	out, err := p.CallTool(ctx, toolName, argsJSON, callOpts...)
	if err != nil {
		var te *prt.ToolError
		if errors.As(err, &te) {
			return req.Replier.Reply(&externaltool.CallResponse{
				Output:  []any{serializable.VString(te.Error())},
				IsError: true,
			})
		}
		if prt.IsBudgetExceeded(err) {
			// Surface as a tool error rather than a transport failure so
			// the agent sees it like any other "this didn't work" and
			// can decide how to react.
			return req.Replier.Reply(&externaltool.CallResponse{
				Output:  []any{serializable.VString(fmt.Sprintf("particle tool exceeded CPU budget: %v", err))},
				IsError: true,
			})
		}
		return fmt.Errorf("particle executor: CallTool: %w", err)
	}

	// Tool output is JSON-encoded. Parse failure is a tool bug (not a
	// transport bug) — surface it as a tool error so the agent can react.
	// JSON null / empty body collapse to an empty Output, since downstream
	// toolResponseToValues can't tolerate a nil entry inside Output.
	var output []any
	if len(out) > 0 {
		v, err := serializable.ReadJSON(bytes.NewReader(out))
		if err != nil {
			return req.Replier.Reply(&externaltool.CallResponse{
				Output:  []any{serializable.VString(fmt.Sprintf("particle tool returned invalid JSON: %v", err))},
				IsError: true,
			})
		}
		if v != nil {
			output = []any{v}
		}
	}
	return req.Replier.Reply(&externaltool.CallResponse{Output: output})
}

func (e *ToolExecutor) replyError(req *externaltool.CallRequest, msg string) error {
	return req.Replier.Reply(&externaltool.CallResponse{
		Output:  []any{serializable.VString(msg)},
		IsError: true,
	})
}

// installedIDFromURL reads the opaque installed-particle ID off the URL host.
// The host is unescaped (the agent_tools_provider PathEscape-encodes it) so
// the returned value matches the original opaque ID emitted by whatever
// loader produced the install.
func installedIDFromURL(u *url.URL) (ID, error) {
	host, err := url.PathUnescape(u.Host)
	if err != nil {
		return "", fmt.Errorf("invalid installed_particle_id %q: %w", u.Host, err)
	}
	if host == "" {
		return "", fmt.Errorf("missing installed_particle_id in %s", u)
	}
	return ID(host), nil
}

func parseKVScopeFromURL(u *url.URL) (configuration.ParticleKVScope, error) {
	q := u.Query().Get("kvScope")
	switch q {
	case "GLOBAL":
		return configuration.ParticleKVScopeGlobal, nil
	case "CONVERSATION":
		return configuration.ParticleKVScopeConversation, nil
	default:
		return 0, fmt.Errorf("invalid kvScope %q", q)
	}
}

func schemeOrEmpty(u *url.URL) string {
	if u == nil {
		return ""
	}
	return u.Scheme
}

