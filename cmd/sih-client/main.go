package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"

	_ "modernc.org/sqlite" // Import the SQLite driver
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/authz"
	mcpqmigrations "github.com/partite-ai/mesh/pkg/datastore/mcpqueue/migrations"
	mcpqruntime "github.com/partite-ai/mesh/pkg/datastore/mcpqueue/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
)

var (
	toolName   string
	toolParams string
)

func main() {
	flag.StringVar(&toolName, "tool-name", "", "Name of the tool to invoke")
	flag.StringVar(&toolParams, "tool-params", "", "Parameters for the tool in JSON format")
	flag.Parse()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	if err := run(ctx); err != nil {
		fmt.Fprint(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	connURL := "file:memdb1?mode=memory&cache=shared&_foreign_keys=true"
	mcpqSdb, err := sql.Open("sqlite", connURL)
	if err != nil {
		return fmt.Errorf("failed to open request database: %w", err)
	}
	defer mcpqSdb.Close()
	mcpqSdb.SetConnMaxIdleTime(-1)
	mcpqSdb.SetConnMaxLifetime(-1)
	mcpqSdb.SetMaxOpenConns(1)

	if err := mcpqmigrations.Migrate(mcpqSdb, "sqlite"); err != nil {
		return fmt.Errorf("failed to migrate conversation database: %w", err)
	}

	sqlitePool, err := sqlitex.NewPool(connURL, sqlitex.PoolOptions{
		PoolSize: 1,
		PrepareConn: sqlite.InitConnection(
			sqlite.ConfigureConnection,
			sqlite.RegisterCustomFunctions,
		),
	})
	if err != nil {
		return fmt.Errorf("failed to create SQLite connection pool: %w", err)
	}

	txp := sqlite.NewSqliteTXProvider(modelg.NewSqliteDB(sqlitePool))
	mcpqDb := tx.NewDB(txp)

	mcpRequestStore := mcpqruntime.NewMcpRequestStore(mcpqDb, txp.ChangeNotifier())

	sihRuntimeInfoStore := mcp.NewMemSIHRuntimeInfoStore()

	endpoints := mcp.NewMcpSIHEndpoints(
		mcpRequestStore,
		&authz.AllowAllScopeChecker{},
		sihRuntimeInfoStore,
	)

	serverErr := make(chan error, 1)
	var srv http.Server
	srv.Addr = ":8080"
	srv.Handler = endpoints
	go func() {
		defer close(serverErr)
		err = srv.ListenAndServe()
		if err != nil {
			serverErr <- fmt.Errorf("failed to start server: %w", err)
		}
	}()

	go func() {
		<-ctx.Done()
		srv.Shutdown(context.Background())
	}()

	pingreq, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "ping",
		"id":      "ping1",
	})

	if err != nil {
		return err
	}

	err = mcpRequestStore.CreateRequest(ctx, "1", "ping1", nil, &mcp.QueueRequest{
		SessionID: "session-1",
		Message:   pingreq,
	})

	if err != nil {
		return err
	}

	_, err = mcpRequestStore.AwaitResponse(ctx, "1", "ping1")
	if err != nil {
		return err
	}

	ri, err := sihRuntimeInfoStore.GetConnectionRuntimeInfo(ctx, "1")
	if err != nil {
		return err
	}

	for _, tool := range ri.Tools {
		fmt.Println(tool.Name)
	}

	if toolName != "" {
		var params map[string]any
		if toolParams != "" {
			if err := json.Unmarshal([]byte(toolParams), &params); err != nil {
				return fmt.Errorf("failed to unmarshal tool parameters: %w", err)
			}
		}

		toolreq, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"method":  "tools/call",
			"id":      "toolcall",
			"params": map[string]any{
				"name":      toolName,
				"arguments": params,
			},
		})

		if err != nil {
			return fmt.Errorf("failed to marshal tool invocation request: %w", err)
		}

		if err := mcpRequestStore.CreateRequest(ctx, "1", "toolcall", nil, &mcp.QueueRequest{
			SessionID: "session-1",
			Message:   toolreq,
		}); err != nil {
			return fmt.Errorf("failed to invoke tool %s: %w", toolName, err)
		}
		fmt.Printf("Tool %s invoked with params: %v\n", toolName, params)
		resp, err := mcpRequestStore.AwaitResponse(ctx, "1", "toolcall")
		if err != nil {
			return err
		}

		fmt.Println(string(resp.Message))
	}

	return nil
}
