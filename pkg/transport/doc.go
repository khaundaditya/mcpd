// Package transport provides MCP transport layer implementations.
//
// Supported transports:
//
//   - HTTP/SSE (Streamable HTTP): The default and recommended transport.
//     Single HTTP endpoint handles JSON-RPC via POST and server-initiated
//     events via SSE. Includes session management, health/readiness probes,
//     metrics, and pprof endpoints. Use for web-based and remote clients.
//
//   - WebSocket: Full-duplex communication over a persistent connection.
//     Lower overhead than HTTP/SSE for high-frequency bidirectional messaging.
//
//   - stdio: Newline-delimited JSON over stdin/stdout. Use for local CLI
//     tools, editor integrations, and embedded servers. Single-session.
//
// All transports implement the [Transport] interface and communicate
// via JSON-RPC 2.0 messages defined in the protocol package.
//
// # Transport Selection
//
//   - Use HTTP/SSE for production deployments, load balancing, and web clients.
//   - Use WebSocket when you need persistent bidirectional streaming.
//   - Use stdio for CLI tools, IDE extensions, and subprocess servers.
//
// # Example (HTTP)
//
//	httpTransport := transport.NewHTTPTransport(srv.HandleSession,
//	    transport.WithAddress(":8080"),
//	    transport.WithLivenessCheck(srv.IsLive),
//	    transport.WithReadinessCheck(srv.IsReady),
//	)
//	srv.SetTransport(httpTransport)
//
// # Example (stdio)
//
//	stdioTransport := transport.NewStdioTransport(srv.HandleSession)
//	srv.SetTransport(stdioTransport)
package transport
