// Package loadtest provides a standalone load test harness for mcpd.
//
// It starts an in-process MCP server and drives concurrent JSON-RPC requests,
// measuring latency percentiles and throughput. No external dependencies required.
//
// Usage:
//
//	go test -v -run=^$ -tags=loadtest ./test/loadtest/ -test.timeout=120s
//
// Or run the binary directly:
//
//	go run ./test/loadtest/ -duration=30s -concurrency=50
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	flagDuration    = flag.Duration("duration", 10*time.Second, "Load test duration")
	flagConcurrency = flag.Int("concurrency", 20, "Number of concurrent workers")
	flagTarget      = flag.String("target", "", "Target URL (if empty, starts embedded server)")
	flagMethod      = flag.String("method", "tools/call", "JSON-RPC method to call")
	flagToolName    = flag.String("tool", "echo", "Tool name for tools/call")
)

func main() {
	flag.Parse()

	target := *flagTarget
	if target == "" {
		fmt.Println("Load test harness for mcpd")
		fmt.Println("Use -target=http://localhost:8080/mcp to test against a running server")
		fmt.Println("Or use 'go test -run TestLoadTest ./test/loadtest/' for integrated testing")
		fmt.Println()
		fmt.Printf("Duration:    %s\n", *flagDuration)
		fmt.Printf("Concurrency: %d\n", *flagConcurrency)
		fmt.Println()
		fmt.Println("No target specified. Provide -target URL.")
		os.Exit(1)
	}

	results := runLoadTest(target, *flagDuration, *flagConcurrency)
	printResults(results, os.Stdout)
}

// LoadTestResult holds the aggregate results of a load test run.
type LoadTestResult struct {
	Duration    time.Duration
	Concurrency int
	Requests    int64
	Errors      int64
	Throughput  float64 // requests per second
	Latencies   []time.Duration
	P50         time.Duration
	P90         time.Duration
	P95         time.Duration
	P99         time.Duration
	Min         time.Duration
	Max         time.Duration
	Mean        time.Duration
	StatusCodes map[int]int64
}

func runLoadTest(target string, duration time.Duration, concurrency int) *LoadTestResult {
	var (
		totalRequests atomic.Int64
		totalErrors   atomic.Int64
		allLatencies  = make([][]time.Duration, concurrency)
		statusCodes   sync.Map
	)

	client := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        concurrency * 2,
			MaxIdleConnsPerHost: concurrency * 2,
			IdleConnTimeout:     90 * time.Second,
		},
	}

	// JSON-RPC request body
	reqBody := buildRequestBody(*flagMethod, *flagToolName)

	ctx, cancel := context.WithTimeout(context.Background(), duration)
	defer cancel()

	var wg sync.WaitGroup
	start := time.Now()

	for i := range concurrency {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			var latencies []time.Duration

			for {
				select {
				case <-ctx.Done():
					allLatencies[workerID] = latencies
					return
				default:
				}

				reqStart := time.Now()
				statusCode, err := sendRequest(client, target, reqBody)
				elapsed := time.Since(reqStart)

				totalRequests.Add(1)
				latencies = append(latencies, elapsed)

				if err != nil {
					totalErrors.Add(1)
				}
				if v, ok := statusCodes.LoadOrStore(statusCode, new(atomic.Int64)); ok {
					v.(*atomic.Int64).Add(1)
				} else {
					v.(*atomic.Int64).Add(1)
				}
			}
		}(i)
	}

	wg.Wait()
	elapsed := time.Since(start)

	// Merge latencies
	var merged []time.Duration
	for _, batch := range allLatencies {
		merged = append(merged, batch...)
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i] < merged[j] })

	codes := make(map[int]int64)
	statusCodes.Range(func(key, value any) bool {
		codes[key.(int)] = value.(*atomic.Int64).Load()
		return true
	})

	result := &LoadTestResult{
		Duration:    elapsed,
		Concurrency: concurrency,
		Requests:    totalRequests.Load(),
		Errors:      totalErrors.Load(),
		Throughput:  float64(totalRequests.Load()) / elapsed.Seconds(),
		Latencies:   merged,
		StatusCodes: codes,
	}

	if len(merged) > 0 {
		result.Min = merged[0]
		result.Max = merged[len(merged)-1]
		result.P50 = percentile(merged, 50)
		result.P90 = percentile(merged, 90)
		result.P95 = percentile(merged, 95)
		result.P99 = percentile(merged, 99)
		result.Mean = meanDuration(merged)
	}

	return result
}

func buildRequestBody(method, toolName string) []byte {
	var params any
	if method == "tools/call" {
		params = map[string]any{
			"name":      toolName,
			"arguments": map[string]any{"message": "load-test-payload"},
		}
	}

	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
	}
	if params != nil {
		req["params"] = params
	}

	data, _ := json.Marshal(req)
	return data
}

func sendRequest(client *http.Client, target string, body []byte) (int, error) {
	req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	if resp.StatusCode >= 400 {
		return resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp.StatusCode, nil
}

func percentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func meanDuration(durations []time.Duration) time.Duration {
	if len(durations) == 0 {
		return 0
	}
	var total time.Duration
	for _, d := range durations {
		total += d
	}
	return total / time.Duration(len(durations))
}

func printResults(r *LoadTestResult, w io.Writer) {
	sep := strings.Repeat("─", 60)
	fmt.Fprintf(w, "\n%s\n", sep)
	fmt.Fprintf(w, "  Load Test Results\n")
	fmt.Fprintf(w, "%s\n", sep)
	fmt.Fprintf(w, "  Duration:     %s\n", r.Duration.Truncate(time.Millisecond))
	fmt.Fprintf(w, "  Concurrency:  %d\n", r.Concurrency)
	fmt.Fprintf(w, "  Requests:     %d\n", r.Requests)
	fmt.Fprintf(w, "  Errors:       %d (%.1f%%)\n", r.Errors, float64(r.Errors)/float64(max(r.Requests, 1))*100)
	fmt.Fprintf(w, "  Throughput:   %.0f req/s\n", r.Throughput)
	fmt.Fprintf(w, "%s\n", sep)
	fmt.Fprintf(w, "  Latency:\n")
	fmt.Fprintf(w, "    Min:    %s\n", r.Min.Truncate(time.Microsecond))
	fmt.Fprintf(w, "    Mean:   %s\n", r.Mean.Truncate(time.Microsecond))
	fmt.Fprintf(w, "    P50:    %s\n", r.P50.Truncate(time.Microsecond))
	fmt.Fprintf(w, "    P90:    %s\n", r.P90.Truncate(time.Microsecond))
	fmt.Fprintf(w, "    P95:    %s\n", r.P95.Truncate(time.Microsecond))
	fmt.Fprintf(w, "    P99:    %s\n", r.P99.Truncate(time.Microsecond))
	fmt.Fprintf(w, "    Max:    %s\n", r.Max.Truncate(time.Microsecond))
	fmt.Fprintf(w, "%s\n", sep)

	if len(r.StatusCodes) > 0 {
		fmt.Fprintf(w, "  Status Codes:\n")
		for code, count := range r.StatusCodes {
			fmt.Fprintf(w, "    %d: %d\n", code, count)
		}
		fmt.Fprintf(w, "%s\n", sep)
	}
}
