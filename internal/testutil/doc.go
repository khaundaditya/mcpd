// Package testutil provides shared test helpers for the mcpd project.
//
// The primary utility is goroutine leak detection via [VerifyNoLeaks],
// which checks for unexpected goroutines after a test completes.
// This avoids a dependency on external packages like go.uber.org/goleak.
package testutil
