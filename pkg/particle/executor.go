package particle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"github.com/partite-ai/mesh/pkg/datastore/tx"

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
// and invokes the tool. A tool runs with no transaction open, and each
// operation on the particle's KV runs in its own transaction on db. The
// credential service opens its own.
type ToolExecutor struct {
	svc *Service
	db  *tx.DB
}

func NewToolExecutor(svc *Service, db *tx.DB) *ToolExecutor {
	return &ToolExecutor{svc: svc, db: db}
}

func (e *ToolExecutor) ResumeToolRequest(context.Context, *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	return nil, externaltool.ErrNeverSuspends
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

	call, err := e.svc.prepareCall(ctx, installedID, toolName, argsJSON, access)
	if err != nil {
		if errors.Is(err, ErrInstallNotFound) {
			return replyError("installed particle not found"), nil
		}
		return nil, err
	}
	return externaltool.NoCommitToolRequest(func(ctx context.Context) (*externaltool.CallResponse, error) {
		out, failure, err := call.run(ctx, call.credentials(),
			&kvInOwnTransactions{db: e.db, store: call.kv()})
		if err != nil {
			return nil, err
		}
		if failure != nil {
			return &externaltool.CallResponse{
				Output:  []any{serializable.VString(failure.Error())},
				IsError: true,
			}, nil
		}

		var output []any
		if len(out) > 0 {
			v, err := serializable.ReadJSON(bytes.NewReader(out))
			if err != nil {
				return &externaltool.CallResponse{
					Output:  []any{serializable.VString(fmt.Sprintf("particle tool returned invalid JSON: %v", err))},
					IsError: true,
				}, nil
			}
			if v != nil {
				output = []any{v}
			}
		}
		return &externaltool.CallResponse{Output: output}, nil
	}), nil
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
