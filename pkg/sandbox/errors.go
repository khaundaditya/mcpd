package sandbox

import "fmt"

// ViolationType classifies the kind of sandbox violation.
type ViolationType string

const (
	// ViolationNetwork indicates a network access violation.
	ViolationNetwork ViolationType = "network"

	// ViolationFilesystem indicates a filesystem access violation.
	ViolationFilesystem ViolationType = "filesystem"

	// ViolationResource indicates a resource limit violation (memory, goroutines, etc.).
	ViolationResource ViolationType = "resource"

	// ViolationPolicy indicates a general policy violation.
	ViolationPolicy ViolationType = "policy"
)

// ViolationError is returned when a sandbox policy check fails.
type ViolationError struct {
	Type    ViolationType
	Message string
}

func (e *ViolationError) Error() string {
	return fmt.Sprintf("sandbox violation (%s): %s", e.Type, e.Message)
}

// IsViolationError returns true if err is a *ViolationError.
func IsViolationError(err error) bool {
	_, ok := err.(*ViolationError)
	return ok
}

// AsViolationError extracts a *ViolationError from err, or returns nil.
func AsViolationError(err error) *ViolationError {
	if ve, ok := err.(*ViolationError); ok {
		return ve
	}
	return nil
}
