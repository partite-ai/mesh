package mcp

import (
	"crypto/rand"
	"encoding/json"
	"fmt"

	sdkjsonrpc "github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// legacyProtocolVersion is the version advertised in the initialize handshake.
// The shape of initialize, tools/list and tools/call is unchanged from
// 2025-03-26 through 2025-11-25, so whichever version a server negotiates back
// is used as-is rather than branched on.
const legacyProtocolVersion = "2025-11-25"

// protocolVersionModern is the first stateless revision: no initialize
// handshake and no protocol-level session.
const protocolVersionModern = "2026-07-28"

// clientName and clientVersion identify this client to MCP servers.
const (
	clientName    = "PartiteMesh"
	clientVersion = "1.0"
)

// encodeInitializeRequest renders an MCP initialize request. It is used to probe
// a protected endpoint for its authorization challenge, and served to remote
// Server Initiated HTTP servers so they can start their own session.
func encodeInitializeRequest(requestID string) ([]byte, error) {
	id, err := sdkjsonrpc.MakeID(requestID)
	if err != nil {
		return nil, err
	}
	params, err := json.Marshal(&sdk.InitializeParams{
		ProtocolVersion: legacyProtocolVersion,
		Capabilities:    &sdk.ClientCapabilities{},
		ClientInfo:      &sdk.Implementation{Name: clientName, Version: clientVersion},
	})
	if err != nil {
		return nil, err
	}
	return sdkjsonrpc.EncodeMessage(&sdkjsonrpc.Request{ID: id, Method: "initialize", Params: params})
}

func generateRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("failed to generate request ID: %v", err))
	}

	return fmt.Sprintf("%x", b[:])
}
