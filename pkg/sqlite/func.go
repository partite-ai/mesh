package sqlite

import (
	"crypto/rand"
	"database/sql/driver"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	sqlite3 "modernc.org/sqlite"
	"zombiezen.com/go/sqlite"
)

func RegisterStdlibFunctions() {
	sqlite3.MustRegisterFunction("partite_gen_random_id",
		&sqlite3.FunctionImpl{
			NArgs: 0,
			Scalar: func(ctx *sqlite3.FunctionContext, args []driver.Value) (driver.Value, error) {
				var idbytes [16]byte
				rand.Read(idbytes[:])

				return hex.EncodeToString(idbytes[:]), nil
			},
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
func RegisterCustomFunctions(conn *sqlite.Conn) error {
	if err := conn.CreateFunction(
		"NOW",
		&sqlite.FunctionImpl{
			NArgs: 0,
			Scalar: func(ctx sqlite.Context, args []sqlite.Value) (sqlite.Value, error) {
				return sqlite.TextValue(time.Now().Format("2006-01-02 15:04:05.999999999-07:00")), nil
			},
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

				s := args[0].Text()
				s = strings.ReplaceAll(s, "\"", "\"\"")
				return sqlite.TextValue(fmt.Sprintf("\"%s\" *", s)), nil
			},
		},
	); err != nil {
		return err
	}
	return nil
}
