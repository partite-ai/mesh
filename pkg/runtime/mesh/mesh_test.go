package mesh

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"iter"
	"net/url"
	"testing"

	"github.com/go-test/deep"
	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/runtime/agent"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

func TestMesh(t *testing.T) {
	var tests = []struct {
		name         string
		makeMesh     func() *Mesh
		inputName    string
		inputValue   serializable.VMap
		expectOutput serializable.Value
	}{
		{
			name: "simple",
			makeMesh: func() *Mesh {
				var b Builder
				an := b.AddAgentNode(
					"agent-1",
					&serializable.TMap{
						Properties: []serializable.TProperty{
							{
								Name:     "input",
								Type:     &serializable.TString{},
								Required: true,
							},
						},
					},
					mockAgent{
						linkName: "SendResponse",
						responseData: serializable.NewMap(
							serializable.ObjectProperty{
								Key:   "response",
								Value: serializable.VString("world"),
							},
						),
					},
					mockAgentContextProvider{},
				)

				b.AddInput("input-1", "test", an, &ResponseDescription{
					Name:        "SendResponse",
					Description: "Send a response",
					MessageType: &serializable.TMap{
						Properties: []serializable.TProperty{
							{
								Name:     "response",
								Type:     &serializable.TString{},
								Required: true,
							},
						},
					},
				})

				mesh, err := b.Build(nil, nil, SimpleDispatcherProvider(nil), nil)
				if err != nil {
					t.Fatalf("Build failed: %v", err)
				}
				return mesh
			},
			inputName: "test",
			inputValue: serializable.NewMap(
				serializable.ObjectProperty{
					Key:   "input",
					Value: serializable.VString("hello"),
				},
			),
			expectOutput: serializable.NewMap(
				serializable.ObjectProperty{
					Key:   "response",
					Value: serializable.VString("world"),
				},
			),
		},
	}

	convoStore := newMockConversationStore()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			mesh := tt.makeMesh()
			convo, err := convoStore.Get(ctx, "test")
			if err != nil {
				t.Fatalf("Get failed: %v", err)
			}
			requestID, err := mesh.Request(ctx, convo, tt.inputName, tt.inputValue)
			if err != nil {
				t.Fatalf("Request failed: %v", err)
			}

			for output, err := range convo.GetRequestOutputs(ctx, requestID) {
				if err != nil {
					t.Fatalf("GetRequestOutputs failed: %v", err)
				}
				if output.OutputType == conversation.RequestOutputTypeError {
					t.Fatalf("Received error output: %v", output.Data)
				}
				if output.OutputType == conversation.RequestOutputTypeResponse {
					if diff := deep.Equal(tt.expectOutput, output.Data); diff != nil {
						t.Errorf("Mesh response diff: %v", diff)
					}
				}
			}
		})
	}
}

type mockConversationStore struct {
	chs       map[conversation.RequestID]chan conversation.RequestOutput
	resources *mockResources
}

func newMockConversationStore() *mockConversationStore {
	return &mockConversationStore{
		chs:       make(map[conversation.RequestID]chan conversation.RequestOutput),
		resources: &mockResources{},
	}
}

func (m *mockConversationStore) New(ctx context.Context) (conversation.Conversation, error) {
	return &mockConversation{
		chs:       m.chs,
		resources: m.resources,
	}, nil
}

func (m *mockConversationStore) Get(ctx context.Context, convoID string) (conversation.Conversation, error) {
	return &mockConversation{
		chs:       m.chs,
		resources: m.resources,
	}, nil
}

type mockConversation struct {
	chs         map[conversation.RequestID]chan conversation.RequestOutput
	resources   *mockResources
	checkpoints []checkpoint.Checkpoint
	tags        []*conversation.Tag
}

func (m *mockConversation) ID() string {
	return "test"
}

func (m *mockConversation) AddRequest(ctx context.Context, inputName string, value serializable.Value, _ ...conversation.RequestOption) (conversation.RequestID, error) {
	id := newID[conversation.RequestID]()
	m.chs[id] = make(chan conversation.RequestOutput, 10)
	return id, nil
}

func (m *mockConversation) Tags() []*conversation.Tag { return m.tags }
func (m *mockConversation) TracingEnabled() bool      { return true }

func (m *mockConversation) RequestTags(ctx context.Context, requestID conversation.RequestID) ([]*conversation.Tag, error) {
	return nil, nil
}

func (m *mockConversation) UpdateRequest(ctx context.Context, requestID conversation.RequestID, updater conversation.RequestUpdater) error {
	return updater(ctx, &mockConversationRequest{
		conv:      m,
		requestID: requestID,
	})
}

func (m *mockConversation) CancelRequest(ctx context.Context, requestID conversation.RequestID) error {
	return nil
}

func (m *mockConversation) GetRequestOutputs(ctx context.Context, requestID conversation.RequestID, opts ...conversation.GetRequestOutputsOption) iter.Seq2[conversation.RequestOutput, error] {
	return func(yield func(conversation.RequestOutput, error) bool) {
		for output := range m.chs[requestID] {
			if !yield(output, nil) {
				return
			}

			if output.OutputType == conversation.RequestOutputTypeError {
				// If the output is an error, we stop yielding further outputs.
				return
			}

			if output.OutputType == conversation.RequestOutputTypeResponse {
				// If the output is a response, we can stop yielding further outputs.
				return
			}

			if output.OutputType == conversation.RequestOutputTypeCancelled {
				// If the output is a cancellation, we can stop yielding further outputs.
				return
			}
		}
	}
}

func (m *mockConversation) GetRequestOutput(ctx context.Context, requestID conversation.RequestID, outputID conversation.RequestOutputID) (conversation.RequestOutput, error) {
	return conversation.RequestOutput{}, fmt.Errorf("not implemented")
}

// mockResources are the resources of the conversations of a mock store.
type mockResources struct {
	list []*resource.Resource
}

func (m *mockConversation) AddResource(ctx context.Context, descriptor *resource.Descriptor) (*resource.Resource, error) {
	for _, r := range m.resources.list {
		if r.Source == descriptor.Source && r.URI == descriptor.URI {
			return r, nil
		}
	}
	r := &resource.Resource{Handle: fmt.Sprintf("r%d", len(m.resources.list)+1), Descriptor: *descriptor}
	m.resources.list = append(m.resources.list, r)
	return r, nil
}

func (m *mockConversation) Resources(ctx context.Context) ([]*resource.Resource, error) {
	return m.resources.list, nil
}

func (m *mockConversation) GetAsset(ctx context.Context, id string) (asset.Asset, error) {
	return nil, fmt.Errorf("assets are not supported")
}

func (m *mockConversation) CreateCheckpoint(ctx context.Context, nodeID string, nodeState serializable.Value, responseLinks []*checkpoint.ResponseLink, actions []*checkpoint.Action) (checkpoint.Checkpoint, error) {
	id := newID[checkpoint.ID]()
	cp := &mockCheckpoint{
		id:        id,
		nodeID:    nodeID,
		responses: responseLinks,
		nodeState: nodeState,
		actions:   actions,
	}
	m.checkpoints = append(m.checkpoints, cp)
	return cp, nil
}

func (m *mockConversation) GetCheckpoint(ctx context.Context, id checkpoint.ID) (checkpoint.Checkpoint, error) {
	for _, cp := range m.checkpoints {
		if cp.ID() == id {
			return cp, nil
		}
	}
	return nil, fmt.Errorf("checkpoint not found: %s", id)
}

func (m *mockConversation) GetAttachment(ctx context.Context, attachmentID string) (serializable.Value, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *mockConversation) UpdateAttachment(ctx context.Context, attachmentID string, updater conversation.AttachmentUpdater) error {
	return fmt.Errorf("not implemented")
}

func (m *mockConversation) GetRequestAttachment(ctx context.Context, requestID conversation.RequestID, attachmentID string) (serializable.Value, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *mockConversation) UpdateRequestAttachment(ctx context.Context, requestID conversation.RequestID, attachmentID string, updater conversation.AttachmentUpdater) error {
	return fmt.Errorf("not implemented")
}

type mockConversationRequest struct {
	conv      *mockConversation
	requestID conversation.RequestID
}

func (r *mockConversationRequest) ID() conversation.RequestID {
	return r.requestID
}

func (r *mockConversationRequest) Tags() []*conversation.Tag {
	return nil
}

func (r *mockConversationRequest) AddTask(ctx context.Context, data serializable.Value, resumeToken serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeTask, data, resumeToken, optional.Optional[conversation.RequestOutputID]{})
}
func (r *mockConversationRequest) AddTaskResponse(ctx context.Context, data serializable.Value, inReplyTo conversation.RequestOutputID) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeTaskResponse, data, nil, optional.Of(inReplyTo))
}
func (r *mockConversationRequest) AddMessage(ctx context.Context, data serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeMessage, data, nil, optional.Optional[conversation.RequestOutputID]{})
}
func (r *mockConversationRequest) AddThinking(ctx context.Context, data serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeThinking, data, nil, optional.Optional[conversation.RequestOutputID]{})
}
func (r *mockConversationRequest) AddResponse(ctx context.Context, data serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeResponse, data, nil, optional.Optional[conversation.RequestOutputID]{})
}
func (r *mockConversationRequest) AddError(ctx context.Context, data serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeError, data, nil, optional.Optional[conversation.RequestOutputID]{})
}

func (r *mockConversationRequest) addOutput(ctx context.Context, itemType conversation.RequestOutputType, data serializable.Value, resumeToken serializable.Value, inReplyTo optional.Optional[conversation.RequestOutputID]) error {
	ch, exists := r.conv.chs[r.requestID]
	if !exists {
		return fmt.Errorf("request not found: %s", r.requestID)
	}
	ch <- conversation.RequestOutput{
		ID:          conversation.RequestOutputID(len(ch)),
		OutputType:  itemType,
		Data:        data,
		ResumeToken: resumeToken,
		InReplyTo:   inReplyTo,
	}
	return nil
}

type mockCheckpoint struct {
	id        checkpoint.ID
	nodeID    string
	responses []*checkpoint.ResponseLink
	nodeState serializable.Value
	actions   []*checkpoint.Action
}

func (m *mockCheckpoint) ID() checkpoint.ID {
	return m.id
}

func (m *mockCheckpoint) NodeID() string {
	return m.nodeID
}

func (m *mockCheckpoint) ResponseLinks() []*checkpoint.ResponseLink {
	return m.responses
}

func (m *mockCheckpoint) NodeState() serializable.Value {
	return m.nodeState
}

func (m *mockCheckpoint) GetActions() []*checkpoint.Action {
	return m.actions
}

func (m *mockCheckpoint) GetActionResults(ctx context.Context) (iter.Seq[checkpoint.ActionResult], error) {
	return func(yield func(checkpoint.ActionResult) bool) {
		for _, a := range m.actions {
			if !yield(checkpoint.NewSimpleActionResult(a.ActionID, a.Results, a.IsError)) {
				return
			}
		}
	}, nil
}

func (m *mockCheckpoint) CompleteAction(ctx context.Context, actionID string, results []serializable.Value, isError bool) (bool, error) {
	found := false
	for _, a := range m.actions {
		if a.ActionID == actionID {
			a.Status = checkpoint.ActionStatusComplete
			a.Results = results
			a.IsError = isError
			found = true
		}
	}

	if !found {
		return false, fmt.Errorf("action not found: %s", actionID)
	}

	for _, a := range m.actions {
		if a.Status != checkpoint.ActionStatusComplete {
			return false, nil
		}
	}

	return true, nil
}

type mockAgent struct {
	linkName     string
	responseData serializable.VMap
}

func (m mockAgent) CountTokens(ctx context.Context, input []model.MessagePart) (int, error) {
	return 0, fmt.Errorf("not implemented")
}

func (m mockAgent) HandleRequest(ctx context.Context, request *agent.Request) (*agent.Response, error) {
	return &agent.Response{
		SelectedActions: []*agent.Action{
			{
				ToolURL: &url.URL{
					Scheme: "response-link",
					Path:   m.linkName,
				},
				Input: m.responseData,
			},
		},
	}, nil
}

type mockAgentContextProvider struct{}

func (mockAgentContextProvider) GetAgentToolDefinitions(ctx context.Context, conversation conversation.Conversation, request conversation.Request) ([]*externaltool.Definition, error) {
	return nil, nil
}

func newID[T ~string]() T {
	var buf [16]byte
	_, err := rand.Read(buf[:])
	if err != nil {
		panic(err)
	}
	return T(hex.EncodeToString(buf[:]))
}

func (mockAgentContextProvider) GetAgentContextParts(context.Context, conversation.Conversation, conversation.Request, serializable.Value) ([]model.MessagePart, error) {
	return nil, nil
}
