package authz

type Scope string

const (
	ScopeConfigurationRead    Scope = "configuration:read"
	ScopeConfigurationWrite   Scope = "configuration:write"
	ScopeMeshConverse         Scope = "mesh:converse"
	ScopeMeshTrace            Scope = "mesh:trace"
	ScopeMcpConnectionConnect Scope = "mcp-connection:connect"
)
