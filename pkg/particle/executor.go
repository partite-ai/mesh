package particle

import (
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

// ToolExecutor handles tool requests on the particle:// scheme. It prepares
// each call, loading the installed particle's active artifact and resolving its
// workspaces, and runner makes it.
type ToolExecutor struct {
	svc    *Service
	runner Runner
}

func NewToolExecutor(svc *Service, runner Runner) *ToolExecutor {
	return &ToolExecutor{svc: svc, runner: runner}
}

func (e *ToolExecutor) ResumeToolRequest(ctx context.Context, req *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	return e.runner.Resume(ctx, req)
}

func (e *ToolExecutor) PrepareToolRequest(ctx context.Context, req *externaltool.CallRequest) (externaltool.ToolRequest, error) {
	if req.ToolURL == nil || req.ToolURL.Scheme != URLScheme {
		return nil, fmt.Errorf("particle executor: unexpected scheme %q", schemeOrEmpty(req.ToolURL))
	}

	installedID, err := installedIDFromURL(req.ToolURL)
	if err != nil {
		return nil, fmt.Errorf("particle executor: %w", err)
	}
	if len(req.ToolURL.Path) < 2 {
		return nil, fmt.Errorf("particle executor: missing tool name in %s", req.ToolURL)
	}
	toolName := req.ToolURL.Path[1:] // drop leading "/"

	argsJSON, err := json.Marshal(req.Input)
	if err != nil {
		return nil, fmt.Errorf("particle executor: marshal input: %w", err)
	}

	access := workspace.AccessContext{}
	if req.Conversation != nil {
		access.ConversationID = req.Conversation.ID()
	}

	call, err := e.svc.PrepareCall(ctx, installedID, toolName, argsJSON, access)
	if err != nil {
		if errors.Is(err, ErrInstallNotFound) {
			return replyError("installed particle not found"), nil
		}
		return nil, err
	}
	return e.runner.Run(ctx, call)
}

func replyError(msg string) externaltool.ToolRequest {
	return externaltool.FixedResponseToolRequest(&externaltool.CallResponse{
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
