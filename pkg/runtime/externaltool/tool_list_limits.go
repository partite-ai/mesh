package externaltool

import "fmt"

// Limits on a tool list a mesh reads from outside: from a relay, an MCP
// server or a particle. Each is held in memory, offered to models and, for a
// relay, stored, so each is bounded where it comes in.
const (
	// MaxTools is far more than a model is offered at once.
	MaxTools = 1000
	// MaxToolNameLength is the longest tool name MCP allows.
	MaxToolNameLength = 128
	// MaxToolBytes bounds one tool's name, description and schemas together.
	MaxToolBytes = 64 << 10
	// MaxToolListBytes bounds every tool of a list together.
	MaxToolListBytes = 4 << 20
)

// ToolListCheck checks a tool list against the limits, one tool at a time, so
// a list read in pages can be stopped as soon as it is over one.
type ToolListCheck struct {
	tools     int
	listBytes int
}

// Add counts a tool named name whose name, description and schemas are size
// bytes together. It returns an error once the list is over a limit.
func (c *ToolListCheck) Add(name string, size int) error {
	switch {
	case name == "":
		return fmt.Errorf("a tool has no name")
	case len(name) > MaxToolNameLength:
		return fmt.Errorf("a tool name is longer than %d bytes", MaxToolNameLength)
	case size > MaxToolBytes:
		return fmt.Errorf("the tool %s is larger than %d bytes", name, MaxToolBytes)
	}
	c.tools++
	c.listBytes += size
	switch {
	case c.tools > MaxTools:
		return fmt.Errorf("the tool list has more than %d tools", MaxTools)
	case c.listBytes > MaxToolListBytes:
		return fmt.Errorf("the tool list is larger than %d bytes", MaxToolListBytes)
	}
	return nil
}
