package boundary

// CheckConversationCreate decides whether caller may create conversation on
// mesh, through route when there is one, and what tags it gets.
func CheckConversationCreate(boundaries []*Boundary, caller CallerAttributes, mesh Mesh, route *Route, conversation Conversation) *Decision {
	return evaluate(ConversationCreate, boundaries, map[string]any{
		"mesh":         mesh,
		"route":        route,
		"conversation": conversation,
		"caller":       caller,
	})
}

// CheckRequestCreate decides whether caller may add request, for intent, to
// conversation on mesh, and what tags it gets.
func CheckRequestCreate(boundaries []*Boundary, caller CallerAttributes, mesh Mesh, route *Route, conversation Conversation, intent string, request Request) *Decision {
	return evaluate(RequestCreate, boundaries, map[string]any{
		"mesh":         mesh,
		"route":        route,
		"intent":       Intent{Name: intent},
		"conversation": conversation,
		"request":      request,
		"caller":       caller,
	})
}

// ListedIntents returns the intents, in order, for which CheckRequestCreate
// allows request.
func ListedIntents(boundaries []*Boundary, caller CallerAttributes, mesh Mesh, route *Route, conversation Conversation, request Request, intents []string) []string {
	listed := make([]string, 0, len(intents))
	for _, intent := range intents {
		if !CheckRequestCreate(boundaries, caller, mesh, route, conversation, intent, request).Refused() {
			listed = append(listed, intent)
		}
	}
	return listed
}

// CheckProvide decides whether an agent answering request in conversation on
// mesh may be provided provided.
func CheckProvide(boundaries []*Boundary, mesh Mesh, route *Route, conversation Conversation, request Request, provided Provided) *Decision {
	action, name := provided.providedAs()
	return evaluate(action, boundaries, map[string]any{
		"mesh":         mesh,
		"route":        route,
		name:           provided,
		"conversation": conversation,
		"request":      request,
	})
}

// CheckToolCall decides whether an agent answering request in conversation on
// mesh may call tool with arguments.
func CheckToolCall(boundaries []*Boundary, mesh Mesh, route *Route, conversation Conversation, request Request, tool Tool, arguments JSONObject) *Decision {
	return evaluate(ToolCall, boundaries, map[string]any{
		"mesh":         mesh,
		"route":        route,
		"tool":         tool,
		"arguments":    arguments,
		"conversation": conversation,
		"request":      request,
	})
}
