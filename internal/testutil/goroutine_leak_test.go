package testutil

import (
	"testing"
)

func TestVerifyNoLeaks_Clean(t *testing.T) {
	// Should not report any leaks — no goroutines launched.
	VerifyNoLeaks(t)
}

func TestParseGoroutines(t *testing.T) {
	sample := `goroutine 1 [running]:
main.main()
	/app/main.go:10 +0x40

goroutine 2 [chan receive]:
runtime.gopark(...)
	/usr/local/go/src/runtime/proc.go:398`

	gs := parseGoroutines(sample)
	if len(gs) != 2 {
		t.Fatalf("got %d goroutines, want 2", len(gs))
	}
	if gs[0].ID != "1" {
		t.Errorf("goroutine[0].ID = %q, want %q", gs[0].ID, "1")
	}
	if gs[1].State != "chan receive" {
		t.Errorf("goroutine[1].State = %q, want %q", gs[1].State, "chan receive")
	}
}

func TestIsKnownGoroutine(t *testing.T) {
	known := goroutineInfo{
		Function: "runtime.goexit()",
		Stack:    "goroutine 1 [running]:\nruntime.goexit()\n\t/go/runtime/proc.go:10",
	}
	if !isKnownGoroutine(known) {
		t.Error("expected runtime goroutine to be known")
	}

	unknown := goroutineInfo{
		Function: "myapp.leakyFunction()",
		Stack:    "goroutine 99 [running]:\nmyapp.leakyFunction()\n\t/app/leak.go:5",
	}
	if isKnownGoroutine(unknown) {
		t.Error("expected unknown goroutine to not be known")
	}
}
