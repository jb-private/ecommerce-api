// Package commerce defines provider-neutral commerce contracts.
package commerce

import "fmt"

// ErrorCode is a stable machine-readable application error identifier.
type ErrorCode string

// Stable public error codes returned by the commerce API.
const (
	CodeInvalidRequest        ErrorCode = "INVALID_REQUEST"
	CodeUnauthorized          ErrorCode = "UNAUTHORIZED"
	CodeForbidden             ErrorCode = "FORBIDDEN"
	CodeConnectionNotFound    ErrorCode = "CONNECTION_NOT_FOUND"
	CodeCapabilityDisabled    ErrorCode = "CAPABILITY_DISABLED"
	CodeCapabilityUnavailable ErrorCode = "CAPABILITY_UNAVAILABLE"
	CodeResourceNotFound      ErrorCode = "RESOURCE_NOT_FOUND"
	CodeProviderUnauthorized  ErrorCode = "PROVIDER_UNAUTHORIZED"
	CodeProviderRateLimited   ErrorCode = "PROVIDER_RATE_LIMITED"
	CodeProviderUnavailable   ErrorCode = "PROVIDER_UNAVAILABLE"
	CodeSyncAlreadyRunning    ErrorCode = "SYNC_ALREADY_RUNNING"
	CodeSyncFailed            ErrorCode = "SYNC_FAILED"
	CodeInternal              ErrorCode = "INTERNAL_ERROR"
)

// Error carries a stable public code while retaining an internal cause.
type Error struct {
	Code      ErrorCode
	Message   string
	Retryable bool
	Cause     error
}

// Error implements error without exposing the wrapped cause.
func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Unwrap returns the internal cause for server-side classification.
func (e *Error) Unwrap() error { return e.Cause }
