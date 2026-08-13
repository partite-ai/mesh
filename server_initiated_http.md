# Server Initiated Http Transport Protocol

The Server Initiated Http transport is an extension to the MCP specification that allows servers to initiate a connection to clients. This is useful to allow for servers located behind a firewall to execute requests on behalf of clients located outside the firewall without exposing public services.

## Configuration
A Server Initiated Http transport requires a `base URL` and a `token` to connect to a client.

## Authentication
All requests from server to client must have an authentication header providing the `token` as a Bearer token (like `Authorization: Bearer <token>`)

## Request Flow
On startup the server sends a `GET` request to `<base URL>/initialize`. The client responds with an JSON-RPC message body containing a MCP Initialize Request.

Next, the server sends a `POST` request to `<base URL>/requests` containing a message structured as
```
{
  "initialize": <initialize response>,
  "tools": <list tools response> 
}
```

The `tools` key is optional, but can allow the client to skip an initial call to `tools/list` to determine available tools.

The client responds to this request with a SSE event stream containing the events with the following message types:

 * `message`
  The `data` member of the event contains a stringified JSON object with the following properties:
    * `client_session_id` - a unique session ID the request is associated with assigned by the client.
    * `message` - a JSONRPC message destined for the server
* `session_termination`
  The `data` member of the event contains a client session id that is being destroyed.
* `keep_alive`
  No useful information is conveyed in this event, it exists solely to keep the connection alive.

Whenever the server has a response or notification to deliver to the client, it sends a `POST` to `<base URL>/submit` with a body consisting of the JSONRPC message to send to the client. The `Mcp-Session-Id` should be set to a client session ID previously sent by the client.