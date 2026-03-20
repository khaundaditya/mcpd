package testutil

import (
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

// goroutineInfo holds parsed goroutine information.
type goroutineInfo struct {
	ID       string
	State    string
	Stack    string
	Function string // top-level function name
}

// knownGoroutines are goroutine function prefixes that are expected to exist
// and should not be reported as leaks. These are standard runtime, testing,
// and infrastructure goroutines.
var knownGoroutines = []string{
	"runtime.",
	"testing.",
	"os/signal.",
	"net/http.(*Server).",
	"internal/poll.",
	"time.Sleep",
	"sync.(*WaitGroup).",
	"main.main",
	"created by os/signal.Notify",
	"created by testing.(*T).Run",
	"created by testing.(*B).run",
	"created by testing.(*M).Run",
	"created by runtime.",
	"created by net/http.(*Server)",
	"created by internal/poll",
	"signal.signal_recv",
	"sigqueue",
	"runtime.goexit",
	"runtime/pprof.",
	"net.(*netFD).",
	"crypto/tls.(*Conn).",
	// Rate limiter cleaner goroutines
	"ratelimit.(*cleaner).",
}

// VerifyNoLeaks checks that no unexpected goroutines are running.
// Call this at the end of a test or in TestMain after all tests complete.
//
// It retries a few times to allow goroutines to finish naturally
// (e.g. deferred cleanups, timer callbacks).
//
// Usage in TestMain:
//
//	func TestMain(m *testing.M) {
//	    code := m.Run()
//	    testutil.VerifyNoLeaksMain(2 * time.Second)
//	    os.Exit(code)
//	}
//
// Usage in individual tests:
//
//	func TestFoo(t *testing.T) {
//	    defer testutil.VerifyNoLeaks(t)
//	    // ... test code ...
//	}
func VerifyNoLeaks(t testing.TB) {
	t.Helper()
	leaked := findLeakedGoroutines(2 * time.Second)
	if len(leaked) > 0 {
		t.Errorf("goroutine leak detected (%d leaked):\n%s", len(leaked), formatLeaks(leaked))
	}
}

// VerifyNoLeaksMain is like VerifyNoLeaks but for use in TestMain
// where a testing.TB is not available. It panics if leaks are found.
func VerifyNoLeaksMain(timeout time.Duration) {
	leaked := findLeakedGoroutines(timeout)
	if len(leaked) > 0 {
		panic("goroutine leak detected in TestMain:\n" + formatLeaks(leaked))
	}
}

// findLeakedGoroutines polls for unexpected goroutines, retrying until
// timeout to give goroutines time to complete naturally.
func findLeakedGoroutines(timeout time.Duration) []goroutineInfo {
	deadline := time.Now().Add(timeout)
	var leaked []goroutineInfo

	for time.Now().Before(deadline) {
		leaked = getUnexpectedGoroutines()
		if len(leaked) == 0 {
			return nil
		}
		runtime.Gosched()
		time.Sleep(50 * time.Millisecond)
	}
	return leaked
}

// getUnexpectedGoroutines returns goroutines not in the known-safe list.
func getUnexpectedGoroutines() []goroutineInfo {
	stacks := allGoroutineStacks()
	goroutines := parseGoroutines(stacks)

	var unexpected []goroutineInfo
	for _, g := range goroutines {
		if !isKnownGoroutine(g) {
			unexpected = append(unexpected, g)
		}
	}
	return unexpected
}

// allGoroutineStacks returns the stack traces of all goroutines.
func allGoroutineStacks() string {
	buf := make([]byte, 1<<20) // 1MB
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			return string(buf[:n])
		}
		buf = make([]byte, len(buf)*2)
	}
}

// parseGoroutines parses the output of runtime.Stack into individual goroutines.
func parseGoroutines(stacks string) []goroutineInfo {
	blocks := strings.Split(stacks, "\n\n")
	goroutines := make([]goroutineInfo, 0, len(blocks))

	for _, block := range blocks {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}

		lines := strings.Split(block, "\n")
		if len(lines) < 2 {
			continue
		}

		// First line: "goroutine 123 [running]:" or "goroutine 456 [chan receive, 5 min]:"
		header := lines[0]
		g := goroutineInfo{Stack: block}

		// Parse ID and state from header
		if idx := strings.Index(header, " ["); idx >= 0 {
			g.ID = strings.TrimPrefix(header[:idx], "goroutine ")
			end := strings.Index(header[idx:], "]")
			if end >= 0 {
				g.State = header[idx+2 : idx+end]
			}
		}

		// Function is the first frame (line after header)
		if len(lines) >= 2 {
			g.Function = strings.TrimSpace(lines[1])
		}

		goroutines = append(goroutines, g)
	}

	return goroutines
}

// isKnownGoroutine returns true if the goroutine matches a known-safe pattern.
func isKnownGoroutine(g goroutineInfo) bool {
	for _, prefix := range knownGoroutines {
		if strings.Contains(g.Function, prefix) {
			return true
		}
		if strings.Contains(g.Stack, prefix) {
			return true
		}
	}
	return false
}

// formatLeaks formats leaked goroutine info for error reporting.
func formatLeaks(leaked []goroutineInfo) string {
	sort.Slice(leaked, func(i, j int) bool {
		return leaked[i].ID < leaked[j].ID
	})

	var sb strings.Builder
	for i, g := range leaked {
		if i > 0 {
			sb.WriteString("\n---\n")
		}
		sb.WriteString(g.Stack)
	}
	return sb.String()
}
