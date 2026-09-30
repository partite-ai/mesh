package particle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/workspace"
)

// URLScheme is the URL scheme used by particle tools.
//
// Tool URLs look like:
//
//	particle://{installed_particle_id}/{tool_name}
const URLScheme = "particle"

// ToolExecutor handles tool requests on the particle:// scheme. It
// resolves the active version for the installed particle, looks up the
// install's workspace bindings, constructs a fresh *runtime.Particle,
// and invokes the tool.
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

	argsJSON, err := json.Marshal(req.Input)
	if err != nil {
		return fmt.Errorf("particle executor: marshal input: %w", err)
	}

	access := workspace.AccessContext{}
	if req.Conversation != nil {
		access.ConversationID = req.Conversation.ID()
	}

	out, failure, err := e.svc.CallTool(ctx, installedID, toolName, argsJSON, access)
	if err != nil {
		if errors.Is(err, ErrInstallNotFound) {
			return e.replyError(req, "installed particle not found")
		}
		return err
	}
	if failure != nil {
		return req.Replier.Reply(&externaltool.CallResponse{
			Output:  []any{serializable.VString(failure.Error())},
			IsError: true,
		})
	}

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

func schemeOrEmpty(u *url.URL) string {
	if u == nil {
		return ""
	}
	return u.Scheme
}
