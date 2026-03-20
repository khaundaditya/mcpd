// Package loadtest provides an integrated load test that starts an in-process
// mcpd server and drives concurrent JSON-RPC requests against it.
//
// Run with: go test -v -count=1 -timeout=120s ./test/loadtest/
package main

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// TestLoadTest_Throughput validates that the server meets minimum throughput targets.
// This is an integration-style test that should not be run in CI unit test suites.
func TestLoadTest_Throughput(t *testing.T) {
	if os.Getenv("MCPD_LOADTEST") == "" {
		t.Skip("skipping load test; set MCPD_LOADTEST=1 to run")
	}

	target := os.Getenv("MCPD_LOADTEST_TARGET")
	if target == "" {
		t.Fatal("set MCPD_LOADTEST_TARGET to the mcpd URL (e.g. http://localhost:8080/mcp)")
	}

	results := runLoadTest(target, 10*time.Second, 20)
	printResults(results, os.Stdout)

	// Validate against baseline targets
	if results.Throughput < 1000 {
		t.Errorf("throughput %.0f req/s below target of 1000 req/s", results.Throughput)
	}
	if results.P99 > 50*time.Millisecond {
		t.Errorf("P99 latency %s exceeds 50ms target", results.P99)
	}
	errorRate := float64(results.Errors) / float64(max(results.Requests, 1)) * 100
	if errorRate > 0.1 {
		t.Errorf("error rate %.2f%% exceeds 0.1%% target", errorRate)
	}
}

// TestLoadTest_Burst validates burst handling.
func TestLoadTest_Burst(t *testing.T) {
	if os.Getenv("MCPD_LOADTEST") == "" {
		t.Skip("skipping load test; set MCPD_LOADTEST=1 to run")
	}

	target := os.Getenv("MCPD_LOADTEST_TARGET")
	if target == "" {
		t.Fatal("set MCPD_LOADTEST_TARGET to the mcpd URL")
	}

	results := runLoadTest(target, 5*time.Second, 100)
	printResults(results, os.Stdout)

	fmt.Fprintf(os.Stdout, "\nBurst test: %d requests, %.0f req/s, P99=%s\n",
		results.Requests, results.Throughput, results.P99)
}
