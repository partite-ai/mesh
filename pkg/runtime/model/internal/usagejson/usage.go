// Package usagejson reads provider usage evidence without losing JSON presence.
// It does not assign vendor semantics or calculate prices.
package usagejson

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
)

type Object map[string]json.RawMessage

func Diagnostic(diagnostics *[]string, code string) {
	if !slices.Contains(*diagnostics, code) {
		*diagnostics = append(*diagnostics, code)
	}
}

func Decode(raw json.RawMessage, diagnostics *[]string) Object {
	var object Object
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, &object); err != nil {
		Diagnostic(diagnostics, "usage_capture_failed")
		return nil
	}
	return object
}

func (o Object) Count(key, field string, diagnostics *[]string) *int64 {
	raw, exists := o[key]
	if !exists || string(raw) == "null" {
		return nil
	}
	n, err := strconv.ParseInt(string(raw), 10, 64)
	if errors.Is(err, strconv.ErrRange) || (err == nil && n > math.MaxInt32) {
		Diagnostic(diagnostics, "token_range_exceeded:"+field)
		return nil
	}
	if err != nil || n < 0 {
		Diagnostic(diagnostics, "invalid_token_count:"+field)
		return nil
	}
	return &n
}

func Sum(field string, diagnostics *[]string, values ...*int64) *int64 {
	var total int64
	for _, value := range values {
		if value == nil {
			return nil
		}
		if *value < 0 {
			Diagnostic(diagnostics, "invalid_token_count:"+field)
			return nil
		}
		if *value > math.MaxInt32-total {
			Diagnostic(diagnostics, "token_range_exceeded:"+field)
			return nil
		}
		total += *value
	}
	return &total
}

func Difference(field string, diagnostics *[]string, total *int64, subsets ...*int64) *int64 {
	if total == nil {
		return nil
	}
	n := *total
	for _, value := range subsets {
		if value == nil {
			return nil
		}
		if *value < 0 || *value > n {
			Diagnostic(diagnostics, "invalid_token_count:"+field)
			return nil
		}
		n -= *value
	}
	return &n
}

func (o Object) String(key string) string {
	var value string
	_ = json.Unmarshal(o[key], &value)
	return value
}
