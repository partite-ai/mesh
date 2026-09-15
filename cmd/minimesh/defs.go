package main

import (
	"encoding/json"
	"fmt"
)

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
	// The mcp servers in the mesh
	McpServers map[string]mcpServerWrapper `json:"mcpServers,omitempty"`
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
	// The model hint for the agent.
	Tags map[string]string `json:"tags,omitempty"`
	// Instructions for the task the agent should perform.
	TaskInstructions string `json:"taskInstructions"`
	// The mcp connections the agent uses.
	McpServers []string `json:"mcpServers,omitempty"`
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
	Type TypeEnum `json:"type"`
	// The items of the array.
	Items *Type `json:"items,omitempty"`
	// The properties of the object.
	Properties map[string]ObjectPropertyType `json:"properties,omitempty"`
	// The required properties of the object.
	Required                []string                 `json:"required,omitempty"`
	XPartiteGroundingConfig *XPartiteGroundingConfig `json:"-"`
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
	Type TypeEnum `json:"type"`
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
	Enabled              bool `json:"enabled"`
	MinimumCitationCount int  `json:"minimumCitationCount"`
	ValidateText         bool `json:"validateText"`
	PreserveCitations    bool `json:"preserveCitations"`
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

type mcpServerWrapper struct {
	Server any
}

func (m *mcpServerWrapper) UnmarshalJSON(content []byte) error {
	var typName struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(content, &typName); err != nil {
		return err
	}

	switch typName.Type {
	case "stdio":
		var server StdioMcpServer
		if err := json.Unmarshal(content, &server); err != nil {
			return err
		}
		m.Server = &server
	case "http":
		var server HttpMcpServer
		if err := json.Unmarshal(content, &server); err != nil {
			return err
		}
		m.Server = &server
	default:
		return fmt.Errorf("unknown mcp server type: %s", typName.Type)
	}
	return nil
}

type StdioMcpServer struct {
	// The command to run the MCP connection.
	Command string `json:"command"`

	// The arguments to the command.
	Args []string `json:"args,omitempty"`

	// The environment variables to set.
	Env map[string]string `json:"env,omitempty"`
}

type HttpMcpServer struct {
	// The URL of the MCP connection.
	URL string `json:"url"`
}

// The complexity of the agent.
type Complexity string

const (
	High   Complexity = "high"
	Low    Complexity = "low"
	Medium Complexity = "medium"
)

type TypeEnum string

const (
	Array   TypeEnum = "array"
	Boolean TypeEnum = "boolean"
	Integer TypeEnum = "integer"
	Number  TypeEnum = "number"
	Object  TypeEnum = "object"
	String  TypeEnum = "string"
)

type TransfersControl string

const (
	No  TransfersControl = "no"
	Yes TransfersControl = "yes"
)
