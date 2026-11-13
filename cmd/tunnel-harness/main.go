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
	"time"

	_ "modernc.org/sqlite" // Import the SQLite driver
	"zombiezen.com/go/sqlite/sqlitex"

	mcpqdb "github.com/partite-ai/mesh/pkg/datastore/mcpqueue"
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

	mcpRequestStore := mcpqruntime.NewMcpRequestStore(mcpqDb, txp.ChangeNotifier(), mcpqdb.NewMcpQueueRequestQueries(mcpqDb))

	sessionStore := mcp.NewMemRelaySessionStore(0)

	// A harness accepts any credential and routes everything to one subscription,
	// so a relay can be pointed at it without provisioning anything.
	harnessStore := &harnessTunnelStore{}

	endpoints := mcp.NewMcpTunnelEndpoints(
		mcpRequestStore,
		sessionStore,
		harnessStore,
		harnessStore,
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

	_, err = mcpRequestStore.SendSynchronousRequest(ctx, "1", "ping1", &mcp.QueueRequest{
		ConversationID: "conv-1",
		Message:        pingreq,
	})
	if err != nil {
		return err
	}

	// The relay answered the ping, so it has attached and declared.
	declared, err := sessionStore.PeekDeclaration(ctx, "1", harnessSubscriptionID)
	if err != nil {
		return err
	}
	if declared == nil {
		return fmt.Errorf("the relay answered without declaring its tools")
	}

	for _, tool := range declared.Tools {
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

		fmt.Printf("Tool %s invoked with params: %v\n", toolName, params)
		resp, err := mcpRequestStore.SendSynchronousRequest(ctx, "1", "toolcall", &mcp.QueueRequest{
			ConversationID: "conv-1",
			Message:        toolreq,
		})
		if err != nil {
			return fmt.Errorf("failed to invoke tool %s: %w", toolName, err)
		}

		fmt.Println(string(resp.Message))
	}

	return nil
}

// harnessTunnelStore accepts any credential and offers a single subscription
// that matches every conversation. It exists so the tunnel protocol can be
// exercised without a configuration database.
type harnessTunnelStore struct{}

const harnessSubscriptionID = "harness"

func (h *harnessTunnelStore) GetSubscriptions(context.Context, string) ([]*mcp.Subscription, error) {
	return []*mcp.Subscription{{ID: harnessSubscriptionID, Name: "harness"}}, nil
}

func (h *harnessTunnelStore) ResolveTunnelKey(_ context.Context, kid, _ string) (*mcp.TunnelKey, error) {
	return &mcp.TunnelKey{
		ID:             kid,
		ConnectionID:   "harness",
		SubscriptionID: harnessSubscriptionID,
		Label:          "harness",
	}, nil
}

func (h *harnessTunnelStore) IsTunnelKeyValid(context.Context, string) (bool, error) {
	return true, nil
}

func (h *harnessTunnelStore) TouchTunnelKey(context.Context, string, time.Time) error { return nil }
