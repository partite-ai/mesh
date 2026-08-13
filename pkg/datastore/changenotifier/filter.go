package changenotifier

import "github.com/partite-ai/mesh/pkg/datastore/common"

func IdEq[T any](id common.EntityID[T]) Filter {
	return &idEqFilter[T]{id: id}
}

type idEqFilter[T any] struct {
	id common.EntityID[T]
}

func (f *idEqFilter[T]) Matches(event Event) (bool, error) {
	var id common.EntityID[T]
	if err := event.ScanColumn("id", &id); err != nil {
		return false, err
	}
	return id == f.id, nil
}

func RelatedIdEq[T any](colName string, id common.EntityID[T]) Filter {
	return &relatedIdEqFilter[T]{colName: colName, id: id}
}

type relatedIdEqFilter[T any] struct {
	colName string
	id      common.EntityID[T]
}

func (f *relatedIdEqFilter[T]) Matches(event Event) (bool, error) {
	var id common.EntityID[T]
	if err := event.ScanColumn(f.colName, &id); err != nil {
		return false, err
	}
	return id == f.id, nil
}

func StringEq(colName string, value string) Filter {
	return &stringEqFilter{colName: colName, value: value}
}

type stringEqFilter struct {
	colName string
	value   string
}

func (f *stringEqFilter) Matches(event Event) (bool, error) {
	var value string
	if err := event.ScanColumn(f.colName, &value); err != nil {
		return false, err
	}
	return value == f.value, nil
}

func IntEq(colName string, value int64) Filter {
	return &intEqFilter{colName: colName, value: value}
}

type intEqFilter struct {
	colName string
	value   int64
}

func (f *intEqFilter) Matches(event Event) (bool, error) {
	var value int64
	if err := event.ScanColumn(f.colName, &value); err != nil {
		return false, err
	}
	return value == f.value, nil
}
