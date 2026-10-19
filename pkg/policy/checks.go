package policy

// CheckConversationCreate decides whether caller may create conversation on
// mesh, through route when there is one.
func CheckConversationCreate(sets []Set, caller Caller, mesh Mesh, route *Route, conversation Conversation) *Decision {
	return evaluate(ConversationCreate, caller, sets, map[string]any{
		"mesh":         mesh,
		"route":        routeVariable(route),
		"conversation": conversation,
	})
}

// CheckRequestCreate decides whether caller may add request, for intent, to
// conversation on mesh.
func CheckRequestCreate(sets []Set, caller Caller, mesh Mesh, route *Route, conversation Conversation, intent string, request Request) *Decision {
	return evaluate(RequestCreate, caller, sets, map[string]any{
		"mesh":         mesh,
		"route":        routeVariable(route),
		"intent":       Intent{Name: intent},
		"conversation": conversation,
		"request":      request,
	})
}

// ListedIntents returns the intents, in order, for which CheckRequestCreate
// allows request: the request caller would make.
func ListedIntents(sets []Set, caller Caller, mesh Mesh, route *Route, conversation Conversation, request Request, intents []string) []string {
	listed := make([]string, 0, len(intents))
	for _, intent := range intents {
		if !CheckRequestCreate(sets, caller, mesh, route, conversation, intent, request).Refused() {
			listed = append(listed, intent)
		}
	}
	return listed
}
