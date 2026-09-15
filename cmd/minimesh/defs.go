// Code generated from JSON Schema using quicktype. DO NOT EDIT.
// To parse and unparse this JSON data, add this code to your project and do:
//
//    defs, err := UnmarshalDefs(bytes)
//    bytes, err = defs.Marshal()

package main

import "encoding/json"

func UnmarshalDefs(data []byte) (Defs, error) {
	var r Defs
	err := json.Unmarshal(data, &r)
	return r, err
}

func (r *Defs) Marshal() ([]byte, error) {
	return json.Marshal(r)
}

// A mesh
type Defs struct {
	// The agents in the mesh
	Agents []Agent `json:"agents,omitempty"`
	// The inputs to the mesh
	Inputs []Input `json:"inputs,omitempty"`
	// The links in the mesh
	Links []Link `json:"links,omitempty"`
	// The MCP connections the mesh uses.
	MCPServers map[string]MCPServer `json:"mcpServers,omitempty"`
}

// An agent
type Agent struct {
	// The complexity of the agent.
	Complexity *Complexity `json:"complexity,omitempty"`
	// The unique identifier of the agent
	ID string `json:"id"`
	// Instructions for the persona the agent should assume.
	Identity string `json:"identity"`
	// The input message to the agent.
	InputMessage Message `json:"inputMessage"`
	// The mcp servers the agent uses.
	MCPServers []string `json:"mcpServers,omitempty"`
	// The tags for the agent.
	Tags map[string]string `json:"tags,omitempty"`
	// Instructions for the task the agent should perform.
	TaskInstructions string `json:"taskInstructions"`
}

// The input message to the agent.
//
// # Message definitions
//
// The response message type.
type Message struct {
	Properties map[string]ObjectPropertyType `json:"properties"`
	Required   []string                      `json:"required,omitempty"`
}

// A type schema.
//
// The items of the array.
//
// A string type schema.
//
// An integer type schema.
//
// A number type schema.
//
// A boolean type schema.
//
// An array type schema.
//
// An object type schema.
type Type struct {
	// The type of the property.
	Type ObjectPropertyTypeType `json:"type"`
	// The items of the array.
	Items *Type `json:"items,omitempty"`
	// The properties of the object.
	Properties map[string]ObjectPropertyType `json:"properties,omitempty"`
	// The required properties of the object.
	Required []string `json:"required,omitempty"`
}

// A type schema.
//
// The items of the array.
//
// A string type schema.
//
// An integer type schema.
//
// A number type schema.
//
// A boolean type schema.
//
// An array type schema.
//
// An object type schema.
type ObjectPropertyType struct {
	// The type of the property.
	Type ObjectPropertyTypeType `json:"type"`
	// The items of the array.
	Items *Type `json:"items,omitempty"`
	// The properties of the object.
	Properties map[string]ObjectPropertyType `json:"properties,omitempty"`
	// The required properties of the object.
	Required []string `json:"required,omitempty"`
	// The description of the property.
	Description             string                   `json:"description"`
	XPartiteGroundingConfig *XPartiteGroundingConfig `json:"x-partite-grounding-config,omitempty"`
}

type XPartiteGroundingConfig struct {
	Enabled              *bool  `json:"enabled,omitempty"`
	MinimumCitationCount *int64 `json:"minimumCitationCount,omitempty"`
	ValidateText         *bool  `json:"validateText,omitempty"`
	PreserveCitations    bool
}

// An input
type Input struct {
	// The unique identifier of the input
	ID string `json:"id"`
	// The name of the input
	Name string `json:"name"`
	// The response description.
	ResponseDescription string `json:"responseDescription"`
	// The response message type.
	ResponseMessageType Message `json:"responseMessageType"`
	// The response name.
	ResponseName string `json:"responseName"`
	// The agent to link to.
	TargetAgent string `json:"targetAgent"`
}

// A link
type Link struct {
	// The description of the link
	Description string `json:"description"`
	// The agent to link from.
	From string `json:"from"`
	// The unique identifier of the link
	ID string `json:"id"`
	// The name of the link
	Name string `json:"name"`
	// The agent to link to.
	To string `json:"to"`
	// Whether the link transfers control.
	TransfersControl *TransfersControl `json:"transfersControl,omitempty"`
	// The response description.
	ResponseDescription *string `json:"responseDescription,omitempty"`
	// The response message type.
	ResponseMessageType *Message `json:"responseMessageType,omitempty"`
	// The response name.
	ResponseName *string `json:"responseName,omitempty"`
}

// A mcp server
type MCPServer struct {
	// The arguments to pass to the command
	Args []string `json:"args,omitempty"`
	// The command to run to launch the MCP server
	Command *string `json:"command,omitempty"`
	// The environment variables to set for the command
	Env  map[string]string `json:"env,omitempty"`
	Type MCPServerType     `json:"type"`
	// URL of the server.
	URL *string `json:"url,omitempty"`
}

// The complexity of the agent.
type Complexity string

const (
	High   Complexity = "high"
	Low    Complexity = "low"
	Medium Complexity = "medium"
)

type ObjectPropertyTypeType string

const (
	Array   ObjectPropertyTypeType = "array"
	Boolean ObjectPropertyTypeType = "boolean"
	Integer ObjectPropertyTypeType = "integer"
	Number  ObjectPropertyTypeType = "number"
	Object  ObjectPropertyTypeType = "object"
	String  ObjectPropertyTypeType = "string"
)

type TransfersControl string

const (
	No  TransfersControl = "no"
	Yes TransfersControl = "yes"
)

type MCPServerType string

const (
	HTTP  MCPServerType = "http"
	Stdio MCPServerType = "stdio"
)
