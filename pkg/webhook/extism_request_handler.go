package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	extism "github.com/extism/go-sdk"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func init() {
	extism.SetLogLevel(extism.LogLevelDebug)
}

type ExtismRequestHandler struct {
	bytecode    []byte
	config      map[string]string
	maxBodySize int64
}

func NewExtismRequestHandler(bytecode []byte, config map[string]string, maxBodySize int64) *ExtismRequestHandler {
	return &ExtismRequestHandler{
		bytecode:    bytecode,
		config:      config,
		maxBodySize: maxBodySize,
	}
}

func (rh *ExtismRequestHandler) HandleRequest(w http.ResponseWriter, request *http.Request, invokeWebhook func(serializable.Value) (conversation.Conversation, conversation.RequestID, error)) {
	manifest := extism.Manifest{
		Wasm: []extism.Wasm{
			extism.WasmData{
				Data: rh.bytecode,
			},
		},
		Memory: &extism.ManifestMemory{
			MaxPages: 16,
		},
		Config: rh.config,
	}

	ctx := request.Context()
	config := extism.PluginConfig{
		EnableWasi: true,
	}

	var writeResponse func(err error)
	writeResponse = func(err error) {
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		} else {
			w.WriteHeader(http.StatusOK)
		}
	}

	processFunctionResponse := true

	plugin, err := extism.NewPlugin(ctx, manifest, config, []extism.HostFunction{
		extism.NewHostFunctionWithStack(
			"getRequestHeader",
			extism.HostFunctionStackCallback(func(ctx context.Context, plugin *extism.CurrentPlugin, stack []uint64) {
				name, err := plugin.ReadString(stack[0])
				if err != nil {
					panic(err)
				}
				value := request.Header.Get(name)
				stack[0], err = plugin.WriteString(value)
				if err != nil {
					panic(err)
				}
			}),
			[]extism.ValueType{extism.ValueTypePTR},
			[]extism.ValueType{extism.ValueTypePTR},
		),
		extism.NewHostFunctionWithStack(
			"setResponse",
			extism.HostFunctionStackCallback(func(ctx context.Context, plugin *extism.CurrentPlugin, stack []uint64) {
				response, err := plugin.ReadBytes(stack[0])
				if err != nil {
					panic(err)
				}

				var responseOverride struct {
					StatusCode int               `json:"statusCode"`
					Headers    map[string]string `json:"headers"`
					Body       string            `json:"body"`
				}
				err = json.Unmarshal(response, &responseOverride)
				if err != nil {
					panic(err)
				}

				writeResponse = func(err error) {
					for k, v := range responseOverride.Headers {
						w.Header().Set(k, v)
					}
					if responseOverride.StatusCode != 0 {
						w.WriteHeader(int(responseOverride.StatusCode))
					} else {
						w.WriteHeader(http.StatusOK)
					}
					if responseOverride.Body != "" {
						w.Write([]byte(responseOverride.Body))
					}
				}

				processFunctionResponse = false
			}),
			[]extism.ValueType{extism.ValueTypePTR},
			[]extism.ValueType{},
		),
		extism.NewHostFunctionWithStack(
			"processWebhook",
			extism.HostFunctionStackCallback(func(ctx context.Context, plugin *extism.CurrentPlugin, stack []uint64) {
				processFunctionResponse = false
				input, err := plugin.ReadBytes(stack[0])
				if err != nil {
					panic(err)
				}

				var inputBody struct {
					Input json.RawMessage `json:"input"`
				}

				err = json.Unmarshal(input, &inputBody)
				if err != nil {
					panic(err)
				}

				var returnValue struct {
					Error          string `json:"error,omitempty"`
					ConversationID string `json:"conversationId,omitempty"`
					RequestID      string `json:"requestId,omitempty"`
					Success        bool   `json:"success"`
				}

				serializeReturn := func() {
					returnBytes, err := json.Marshal(returnValue)
					if err != nil {
						panic(err)
					}
					stack[0], err = plugin.WriteBytes(returnBytes)
					if err != nil {
						panic(err)
					}
				}

				hookBody, err := serializable.ReadJSON(bytes.NewReader(inputBody.Input))
				if err != nil {
					log.Error(ctx, "error reading plugin output", "error", err)
					returnValue.Error = err.Error()
					serializeReturn()
					return
				}

				convo, requestID, err := invokeWebhook(hookBody)
				if err != nil {
					log.Error(ctx, "error invoking webhook", "error", err)
					returnValue.Error = err.Error()
					serializeReturn()
					return
				}

				returnValue.Success = true
				returnValue.ConversationID = string(convo.ID())
				returnValue.RequestID = string(requestID)
				serializeReturn()

			}),
			[]extism.ValueType{extism.ValueTypePTR},
			[]extism.ValueType{extism.ValueTypePTR},
		),
	})

	if err != nil {
		log.Error(ctx, "failed to create plugin", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	defer plugin.Close(ctx)

	plugin.AllowedHosts = []string{}
	plugin.AllowedPaths = map[string]string{}

	plugin.SetLogger(func(ll extism.LogLevel, s string) {
		switch ll {
		case extism.LogLevelDebug:
			log.Debug(ctx, s)
		case extism.LogLevelInfo:
			log.Info(ctx, s)
		case extism.LogLevelWarn:
			log.Warn(ctx, s)
		case extism.LogLevelError:
			log.Error(ctx, s)
		default:
			log.Info(ctx, s)
		}
	})

	bodyReader := http.MaxBytesReader(w, request.Body, rh.maxBodySize)
	defer bodyReader.Close()

	body, err := io.ReadAll(bodyReader)
	if err != nil {
		log.Error(request.Context(), "error reading request body", "error", err)
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	_, hookData, err := plugin.CallWithContext(ctx, "onWebhookReceived", body)

	if !processFunctionResponse {
		writeResponse(nil)
		return
	}

	if err != nil {
		log.Error(ctx, "plugin call failed", "error", err)
		writeResponse(err)
		return
	}

	if hookData == nil {
		hookData = body
	}

	hookBody, err := serializable.ReadJSON(bytes.NewReader(hookData))
	if err != nil {
		log.Error(ctx, "error reading plugin output", "error", err)
		writeResponse(err)
		return
	}

	_, _, err = invokeWebhook(hookBody)
	if err != nil {
		log.Error(ctx, "error invoking webhook", "error", err)
		writeResponse(err)
		return
	}

	writeResponse(nil)
}
