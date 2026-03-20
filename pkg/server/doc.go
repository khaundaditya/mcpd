// Package server provides the MCP server lifecycle management.
//
// # Builder Pattern
//
// Use [NewBuilder] to construct a server:
//
//	srv, err := server.NewBuilder("my-server", "1.0.0").
//	    WithConfig(cfg).
//	    WithCapabilities(caps).
//	    Build()
//
// The builder validates required fields and creates the server with protocol
// handling, lifecycle management, and health check support.
//
// # Lifecycle
//
// Server state transitions: New → Starting → Ready → Stopping → Stopped.
//
//   - [Server.Start] runs startup checks, transitions to Ready, blocks until done
//   - [Server.Close] initiates graceful shutdown
//   - [Server.IsLive] returns true for Starting/Ready/Stopping
//   - [Server.IsReady] returns true only for Ready
//
// # Session Handling
//
// [Server.HandleSession] manages per-client sessions:
//
//   - Protocol handshake (initialize/initialized)
//   - Version negotiation
//   - Method dispatch to registered [Handler] functions
//   - Notification handling
//   - In-flight request tracking for graceful drain
//
// # Method Registration
//
// Register handlers via [Server.Handle]:
//
//	srv.Handle("tools/call", handlers.HandleToolsCall)
//
// # Config Hot-Reload
//
// [Server.SetConfig] replaces the config at runtime.
// [Server.OnConfigChange] registers a callback for updates.
//
// # Backwards Compatibility
//
// [New] provides a simpler constructor for basic use cases.
// For new code, prefer [NewBuilder].
package server
