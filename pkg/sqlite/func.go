package sqlite

import (
	"crypto/rand"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	sqlite3 "modernc.org/sqlite"
	"zombiezen.com/go/sqlite"
)

var registerStdlibOnce sync.Once

// nowFormat is how NOW() writes the time, in UTC, which is how modelg writes a
// time.Time, so the two compare as text whatever zone the host is in.
const nowFormat = "2006-01-02 15:04:05.999999999-07:00"

// RegisterStdlibFunctions registers mesh's functions with the database/sql
// SQLite driver. Calling it again does nothing.
func RegisterStdlibFunctions() {
	registerStdlibOnce.Do(func() {
		sqlite3.MustRegisterFunction("NOW",
			&sqlite3.FunctionImpl{
				NArgs: 0,
				Scalar: func(ctx *sqlite3.FunctionContext, args []driver.Value) (driver.Value, error) {
					return time.Now().UTC().Format(nowFormat), nil
				},
			})
		sqlite3.MustRegisterFunction("partite_gen_random_id",
			&sqlite3.FunctionImpl{
				NArgs: 0,
				Scalar: func(ctx *sqlite3.FunctionContext, args []driver.Value) (driver.Value, error) {
					var idbytes [16]byte
					rand.Read(idbytes[:])

					return hex.EncodeToString(idbytes[:]), nil
				},
			})
	})
}

func InitConnection(fns ...func(*sqlite.Conn) error) func(*sqlite.Conn) error {
	return func(conn *sqlite.Conn) error {
		for _, fn := range fns {
			if err := fn(conn); err != nil {
				return err
			}
		}

		return nil
	}
}

// A search uses at most searchMaxWords words, within its first searchMaxChars
// characters, and ignores the rest.
const (
	searchMaxChars = 200
	searchMaxWords = 8
)

func RegisterCustomFunctions(conn *sqlite.Conn) error {
	if err := conn.CreateFunction(
		"NOW",
		&sqlite.FunctionImpl{
			NArgs: 0,
			Scalar: func(ctx sqlite.Context, args []sqlite.Value) (sqlite.Value, error) {
				return sqlite.TextValue(time.Now().UTC().Format(nowFormat)), nil
			},
			AllowIndirect: true,
		},
	); err != nil {
		return err
	}

	// partite_json_array_contains is set containment over JSON arrays of strings,
	// which is how a subscription's criteria are compared against a message's
	// tags. Postgres gets the same name as an inlineable SQL function, so one SQL
	// text works on both and the planner can still reach the GIN index.
	if err := conn.CreateFunction(
		"partite_json_array_contains",
		&sqlite.FunctionImpl{
			NArgs: 2,
			Scalar: func(ctx sqlite.Context, args []sqlite.Value) (sqlite.Value, error) {
				contains, err := jsonArrayContains(args[0].Text(), args[1].Text())
				if err != nil {
					return sqlite.Value{}, err
				}
				return sqliteBool(contains), nil
			},
			Deterministic: true,
			AllowIndirect: true,
		},
	); err != nil {
		return err
	}

	// partite_json_array_has tests membership of one string, which is how a
	// relay's declared tool hashes are compared against the one a queued call
	// requires.
	if err := conn.CreateFunction(
		"partite_json_array_has",
		&sqlite.FunctionImpl{
			NArgs: 2,
			Scalar: func(ctx sqlite.Context, args []sqlite.Value) (sqlite.Value, error) {
				has, err := jsonArrayHas(args[0].Text(), args[1].Text())
				if err != nil {
					return sqlite.Value{}, err
				}
				return sqliteBool(has), nil
			},
			Deterministic: true,
			AllowIndirect: true,
		},
	); err != nil {
		return err
	}

	if err := conn.CreateFunction(
		"partite_gen_random_id",
		&sqlite.FunctionImpl{
			NArgs: 0,
			Scalar: func(ctx sqlite.Context, args []sqlite.Value) (sqlite.Value, error) {
				var idbytes [16]byte
				rand.Read(idbytes[:])

				return sqlite.TextValue(hex.EncodeToString(idbytes[:])), nil
			},
			AllowIndirect: true,
		},
	); err != nil {
		return err
	}

	if err := conn.CreateFunction(
		"partite_search_query",
		&sqlite.FunctionImpl{
			NArgs: 1,
			Scalar: func(ctx sqlite.Context, args []sqlite.Value) (sqlite.Value, error) {
				if args[0].Type() != sqlite.TypeText {
					return sqlite.Value{}, fmt.Errorf("expected text argument, got %s", args[0].Type())
				}

				// A search uses its first searchMaxWords words, within its
				// first searchMaxChars characters, as on Postgres.
				s := args[0].Text()
				if runes := []rune(s); len(runes) > searchMaxChars {
					s = string(runes[:searchMaxChars])
				}
				words := strings.Fields(s)
				s = strings.Join(words[:min(len(words), searchMaxWords)], " ")
				s = strings.ReplaceAll(s, "\"", "\"\"")
				return sqlite.TextValue(fmt.Sprintf("\"%s\" *", s)), nil
			},
		},
	); err != nil {
		return err
	}
	return nil
}

// jsonArrayContains reports whether every element of contained appears in
// container, both JSON arrays. Objects use recursive field containment, as on Postgres.
//
// An empty or absent contained set is contained in anything, so a subscription
// with no criteria matches every message without a separate query.
func jsonArrayContains(container, contained string) (bool, error) {
	want, err := jsonElements(contained, "the contained value")
	if err != nil {
		return false, err
	}
	if len(want) == 0 {
		return true, nil
	}

	have, err := jsonElements(container, "the container")
	if err != nil {
		return false, err
	}
	for _, w := range want {
		if !slices.ContainsFunc(have, func(h any) bool { return jsonValueContains(h, w) }) {
			return false, nil
		}
	}
	return true, nil
}

func jsonElements(raw, what string) ([]any, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var elements []any
	if err := json.Unmarshal([]byte(raw), &elements); err != nil {
		return nil, fmt.Errorf("reading %s: %w", what, err)
	}
	return elements, nil
}

func jsonValueContains(have, want any) bool {
	switch w := want.(type) {
	case map[string]any:
		h, ok := have.(map[string]any)
		if !ok {
			return false
		}
		for key, value := range w {
			actual, exists := h[key]
			if !exists || !jsonValueContains(actual, value) {
				return false
			}
		}
		return true
	case []any:
		h, ok := have.([]any)
		if !ok {
			return false
		}
		for _, value := range w {
			if !slices.ContainsFunc(h, func(actual any) bool { return jsonValueContains(actual, value) }) {
				return false
			}
		}
		return true
	default:
		return have == want
	}
}

// jsonArrayHas reports whether a JSON array of strings holds want.
//
// An empty or absent array holds nothing, which is the answer that matters: a
// relay that declared no tools can claim no tool calls.
func jsonArrayHas(array, want string) (bool, error) {
	have, err := jsonStrings(array, "the array")
	if err != nil {
		return false, err
	}
	return slices.Contains(have, want), nil
}

func jsonStrings(raw, what string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("reading %s: %w", what, err)
	}
	return out, nil
}

func sqliteBool(v bool) sqlite.Value {
	if v {
		return sqlite.IntegerValue(1)
	}
	return sqlite.IntegerValue(0)
}
