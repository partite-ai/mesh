package mcp

type initResponseResult struct {
	ProtocolVersion string `json:"protocolVersion"`
	Capabilities    struct {
		Tools     *struct{} `json:"tools"`
		Resources *struct{} `json:"resources"`
	} `json:"capabilities"`
}

type listToolsResult struct {
	Tools []struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		InputSchema map[string]any `json:"inputSchema"`
		Annotations ToolAnnotation `json:"annotations"`
	} `json:"tools"`
}
