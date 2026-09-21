package main

import (
	"context"
	"errors"
	"fmt"

	mnemonicsqlite "github.com/partite-ai/mnemonic/store/sqlite"

	"github.com/partite-ai/mesh/pkg/memory"
)

// openMemoryStore opens the SQLite file that holds the records of memory,
// creating the file and its schema where they are absent.
func openMemoryStore(ctx context.Context, uri string) (*mnemonicsqlite.Store, error) {
	if uri == "" {
		return nil, errors.New("memory: no database uri")
	}
	store, err := mnemonicsqlite.Open(ctx, uri)
	if err != nil {
		return nil, fmt.Errorf("memory: open the store: %w", err)
	}
	return store, nil
}

// memorySettings are what a configuration provider needs to open the memory
// engine, apart from where it reads its configuration.
type memorySettings struct {
	store *mnemonicsqlite.Store

	extractWorkers     int
	consolidateWorkers int
	embedWorkers       int
}

func (s *memorySettings) openMemory(ctx context.Context,
	configuration memory.Configuration,
) (*memory.Service, error) {
	held, err := memory.New(ctx, s.store, configuration,
		s.extractWorkers, s.consolidateWorkers, s.embedWorkers)
	if err != nil {
		return nil, err
	}
	return held, nil
}
