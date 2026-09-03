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
