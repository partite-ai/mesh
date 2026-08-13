package configuration

import (
	"context"
	"fmt"
)

func (q MemorySlotQueries) CreateMemorySlotForAgent(ctx context.Context, agentID AgentID, params *MemorySlotCreateParams) (*MemorySlot, error) {
	agentVersion, err := q.copyLatestAgentVersion(ctx, agentID)
	if err != nil {
		return nil, err
	}

	return q.createMemorySlotForAgentVersion(ctx, agentVersion.ID, params)
}

func (q MemorySlotQueries) CreateMemorySlotForAgentVersion(ctx context.Context, agentVersionID AgentVersionID, params *MemorySlotCreateParams) (*MemorySlot, error) {
	return q.createMemorySlotForAgentVersion(ctx, agentVersionID, params)
}

func (q MemorySlotQueries) DeleteMemorySlotForAgent(ctx context.Context, agentID AgentID, name string) error {
	agentVersion, err := q.copyLatestAgentVersion(ctx, agentID)
	if err != nil {
		return err
	}

	return q.deleteMemorySlotForAgentVersion(ctx, agentVersion.ID, name)
}

func (q MemorySlotQueries) DeleteMemorySlotForAgentVersion(ctx context.Context, agentVersionID AgentVersionID, name string) error {
	return q.deleteMemorySlotForAgentVersion(ctx, agentVersionID, name)
}

func (q MemorySlotQueries) UpdateMemorySlotForAgent(ctx context.Context, agentID AgentID, name string, params *MemorySlotUpdateParams) (*MemorySlot, error) {
	agentVersion, err := q.copyLatestAgentVersion(ctx, agentID)
	if err != nil {
		return nil, err
	}

	return q.UpdateMemorySlotForAgentVersion(ctx, agentVersion.ID, name, params)
}

func (q MemorySlotQueries) UpdateMemorySlotForAgentVersion(ctx context.Context, agentVersionID AgentVersionID, name string, params *MemorySlotUpdateParams) (*MemorySlot, error) {
	slots, err := q.GetMemorySlotsForAgentVersion(ctx, agentVersionID)
	if err != nil {
		return nil, err
	}

	for _, slot := range slots {
		if slot.Name == name {
			create := MemorySlotCreateParams{
				Name:        slot.Name,
				Scope:       slot.Scope,
				Description: slot.Description,
				MemoryType:  slot.MemoryType,
				CanRead:     slot.CanRead,
				CanWrite:    slot.CanWrite,
			}
			if params.Name.IsSet() {
				create.Name = params.Name.Value()
			}
			if params.Scope.IsSet() {
				create.Scope = params.Scope.Value()
			}
			if params.Description.IsSet() {
				create.Description = params.Description.Value()
			}
			if params.MemoryType.IsSet() {
				create.MemoryType = params.MemoryType.Value()
			}
			if params.CanRead.IsSet() {
				create.CanRead = params.CanRead
			}
			if params.CanWrite.IsSet() {
				create.CanWrite = params.CanWrite
			}

			return q.updateMemorySlot(ctx, slot.ID, &create)
		}
	}

	return nil, fmt.Errorf("memory slot %s not found", name)
}
