package sqlite

import (
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	"github.com/partite-ai/modelg"
	"zombiezen.com/go/sqlite"
)

type iteratorEvent struct {
	eventType changenotifier.EventType
	tableName string
	itr       *sqlite.ChangesetIterator
	columnMap map[string]int
}

func (e *iteratorEvent) Type() changenotifier.EventType {
	return e.eventType
}

func (e *iteratorEvent) TableName() string {
	return e.tableName
}

func (e *iteratorEvent) ScanColumn(name string, dest any) error {
	colIndex, ok := e.columnMap[name]
	if !ok {
		return fmt.Errorf("column %s not found in change event", name)
	}

	var value sqlite.Value
	var err error
	switch e.eventType {
	case changenotifier.EventTypeInsert:
		value, err = e.itr.New(colIndex)
	case changenotifier.EventTypeUpdate:
		pk, pkErr := e.itr.PrimaryKey()
		if pkErr != nil {
			return fmt.Errorf("failed to get primary key: %w", pkErr)
		}
		if pk[colIndex] {
			value, err = e.itr.Old(colIndex)
		} else {
			value, err = e.itr.New(colIndex)
		}
	case changenotifier.EventTypeDelete:
		value, err = e.itr.Old(colIndex)
	}

	if err != nil {
		return fmt.Errorf("failed to get value for column %s: %w", name, err)
	}

	switch value.Type() {
	case sqlite.TypeNull:
		return modelg.ConvertAssign(dest, nil)
	case sqlite.TypeInteger:
		return modelg.ConvertAssign(dest, value.Int64())
	case sqlite.TypeFloat:
		return modelg.ConvertAssign(dest, value.Float())
	case sqlite.TypeText:
		b := []byte(value.Text())
		dup := make([]byte, len(b))
		copy(dup, b)
		return modelg.ConvertAssign(dest, string(dup))
	case sqlite.TypeBlob:
		b := value.Blob()
		dup := make([]byte, len(b))
		copy(dup, b)
		return modelg.ConvertAssign(dest, dup)
	default:
		return fmt.Errorf("unsupported value type: %s", value.Type())
	}
}

func (e *iteratorEvent) getColumn(name string) (any, error) {
	colIndex, ok := e.columnMap[name]
	if !ok {
		return nil, fmt.Errorf("column %s not found in change event", name)
	}

	var value sqlite.Value
	var err error
	switch e.eventType {
	case changenotifier.EventTypeInsert:
		value, err = e.itr.New(colIndex)
	case changenotifier.EventTypeUpdate:
		pk, pkErr := e.itr.PrimaryKey()
		if pkErr != nil {
			return nil, fmt.Errorf("failed to get primary key: %w", pkErr)
		}
		if pk[colIndex] {
			value, err = e.itr.Old(colIndex)
		} else {
			value, err = e.itr.New(colIndex)
		}
	case changenotifier.EventTypeDelete:
		value, err = e.itr.Old(colIndex)
	}

	if err != nil {
		return nil, fmt.Errorf("failed to get value for column %s: %w", name, err)
	}

	switch value.Type() {
	case sqlite.TypeNull:
		return nil, nil
	case sqlite.TypeInteger:
		return value.Int64(), nil
	case sqlite.TypeFloat:
		return value.Float(), nil
	case sqlite.TypeText:
		b := []byte(value.Text())
		dup := make([]byte, len(b))
		copy(dup, b)
		return string(dup), nil
	case sqlite.TypeBlob:
		b := value.Blob()
		dup := make([]byte, len(b))
		copy(dup, b)
		return dup, nil
	default:
		return nil, fmt.Errorf("unsupported value type: %s", value.Type())
	}
}

func (e *iteratorEvent) materialize() (*materializedEvent, error) {
	data := make(map[string]any, len(e.columnMap))
	for k := range e.columnMap {
		val, err := e.getColumn(k)
		if err != nil {
			return nil, fmt.Errorf("failed to get column %s: %w", k, err)
		}
		data[k] = val
	}

	return &materializedEvent{
		eventType: e.eventType,
		tableName: e.tableName,
		data:      data,
	}, nil
}

type materializedEvent struct {
	eventType changenotifier.EventType
	tableName string
	data      map[string]any
}

func (e *materializedEvent) Type() changenotifier.EventType {
	return e.eventType
}

func (e *materializedEvent) TableName() string {
	return e.tableName
}

func (e *materializedEvent) ScanColumn(name string, dest any) error {
	if val, ok := e.data[name]; ok {
		return modelg.ConvertAssign(dest, val)
	}
	return fmt.Errorf("column %s not found in materialized event", name)
}
