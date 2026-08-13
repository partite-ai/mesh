package mesh

import (
	"github.com/partite-ai/mesh/pkg/runtime/binding"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type Builder struct {
	inputLinks []*InputLinkBuilder
	agents     []*AgentNodeBuilder
}

func (b *Builder) AddInput(id, name string, node NodeBuilder, resp *ResponseDescription) *InputLinkBuilder {
	ib := &InputLinkBuilder{
		id:        id,
		name:      name,
		node:      node,
		responses: []*ResponseDescription{resp},
	}
	b.inputLinks = append(b.inputLinks, ib)
	return ib
}

func (b *Builder) AddAgentNode(id string, schema *serializable.TMap, agent AgentNodeHandler, toolProvider AgentToolProvider) *AgentNodeBuilder {
	ab := &AgentNodeBuilder{
		id:                 id,
		inputContentSchema: schema,
		agent:              agent,
		toolProvider:       toolProvider,
	}
	b.agents = append(b.agents, ab)
	return ab
}

func (b *Builder) Build(
	modelSet model.Set,
	toolRequestHandler ToolRequestHandler,
	dispatcherProvider ActionDispatcherProvider,
	eventHooks []eventhooks.EventHook,
) (*Mesh, error) {
	var mesh Mesh
	nodesByBuilder := make(map[NodeBuilder]Node)
	linksByID := make(map[LinkID]*link)
	nodesByID := make(map[NodeID]Node)

	nodesByID[outputNodeID] = &outputNode{}

	for _, ab := range b.agents {
		an := &agentNode{
			id:                         NodeID(ab.id),
			mesh:                       &mesh,
			agent:                      ab.agent,
			links:                      make([]*link, 0, len(ab.links)),
			toolProvider:               ab.toolProvider,
			sendThinkingToUser:         ab.sendThinkingToUser,
			sendMessagesToUser:         ab.sendMessagesToUser,
			includeConversationHistory: ab.preserveConversationHistory,
		}
		nodesByBuilder[ab] = an
		nodesByID[an.id] = an
	}

	for _, ab := range b.agents {
		an := nodesByBuilder[ab].(*agentNode)
		for _, lb := range ab.links {
			l := &link{
				id:               LinkID(lb.id),
				name:             lb.name,
				description:      lb.description,
				node:             nodesByBuilder[lb.to],
				messageType:      lb.to.getMessageType(),
				enabledBinding:   lb.enabledBinding,
				transfersControl: lb.transfersControl,
				responses:        lb.responseMap(),
			}
			linksByID[l.id] = l

			an.links = append(an.links, l)
		}
	}

	inputLinksByName := make(map[string]*link)
	for _, il := range b.inputLinks {
		l := &link{
			id:             LinkID(il.id),
			node:           nodesByBuilder[il.node],
			messageType:    il.node.getMessageType(),
			responses:      il.responseMap(),
			enabledBinding: binding.Const(true),
		}
		linksByID[l.id] = l
		inputLinksByName[il.name] = l
	}

	var executor ActionExecutor

	executor.toolRequestHandler = toolRequestHandler
	executor.links = linksByID
	executor.nodes = nodesByID

	dispatcher := dispatcherProvider(&executor)
	executor.dispatcher = dispatcher

	mesh.inputLinks = inputLinksByName
	mesh.links = linksByID
	mesh.modelSet = modelSet
	mesh.executor = &executor
	mesh.eventHooks = eventHooks

	return &mesh, nil
}

type NodeBuilder interface {
	getMessageType() *serializable.TMap
}

type InputLinkBuilder struct {
	id        string
	name      string
	node      NodeBuilder
	responses []*ResponseDescription
}

func (b *InputLinkBuilder) AddResponse(id string, resp *ResponseDescription) *InputLinkBuilder {
	b.responses = append(b.responses, resp)

	return b
}

func (b *InputLinkBuilder) responseMap() map[string]*ResponseDescription {
	m := make(map[string]*ResponseDescription)
	for _, r := range b.responses {
		m[r.Name] = r
	}
	return m
}

type AgentNodeBuilder struct {
	id                          string
	agent                       AgentNodeHandler
	inputContentSchema          *serializable.TMap
	links                       []*LinkBuilder
	toolProvider                AgentToolProvider
	sendThinkingToUser          bool
	sendMessagesToUser          bool
	preserveConversationHistory bool
}

func (b *AgentNodeBuilder) AddTransferLink(id, name, description string, to *AgentNodeBuilder) *LinkBuilder {
	lb := &LinkBuilder{
		id:               id,
		name:             name,
		description:      description,
		to:               to,
		transfersControl: true,
		enabledBinding:   binding.Const(true),
	}
	b.links = append(b.links, lb)

	return lb
}

func (b *AgentNodeBuilder) AddResponseLink(id, name, description string, to *AgentNodeBuilder, resp *ResponseDescription) *LinkBuilder {
	lb := &LinkBuilder{
		id:             id,
		name:           name,
		description:    description,
		to:             to,
		responses:      []*ResponseDescription{resp},
		enabledBinding: binding.Const(true),
	}
	b.links = append(b.links, lb)

	return lb
}

func (b *AgentNodeBuilder) SetSendThinkingToUser(send bool) {
	b.sendThinkingToUser = send
}

func (b *AgentNodeBuilder) SetSendMessagesToUser(send bool) {
	b.sendMessagesToUser = send
}

func (b *AgentNodeBuilder) SetPreserveConversationHistory(preserve bool) {
	b.preserveConversationHistory = preserve
}

func (b *AgentNodeBuilder) getMessageType() *serializable.TMap {
	return b.inputContentSchema
}

type LinkBuilder struct {
	id               string
	name             string
	description      string
	to               NodeBuilder
	transfersControl bool
	responses        []*ResponseDescription
	enabledBinding   binding.Binding[bool]
}

func (b *LinkBuilder) SetEnabledBinding(binding binding.Binding[bool]) {
	b.enabledBinding = binding
}

func (b *LinkBuilder) AddResponse(id string, resp *ResponseDescription) *LinkBuilder {
	b.responses = append(b.responses, resp)
	return b
}

func (b *LinkBuilder) responseMap() map[string]*ResponseDescription {
	m := make(map[string]*ResponseDescription)
	for _, r := range b.responses {
		m[r.Name] = r
	}
	return m
}
