package errors

import (
	"errors"
	"fmt"
	"log"
)

// ErrorCode represents a type of error
type ErrorCode string

const (
	// ErrorCodeNotFound indicates a resource was not found
	ErrorCodeNotFound ErrorCode = "NOT_FOUND"
	// ErrorCodeInvalidInput indicates invalid input
	ErrorCodeInvalidInput ErrorCode = "INVALID_INPUT"
	// ErrorCodeInternal indicates an internal server error
	ErrorCodeInternal ErrorCode = "INTERNAL_ERROR"
	// ErrorCodeConflict indicates a conflict (e.g., resource already exists)
	ErrorCodeConflict ErrorCode = "CONFLICT"
	// ErrorCodeUnauthorized indicates unauthorized access
	ErrorCodeUnauthorized ErrorCode = "UNAUTHORIZED"
)

// AppError represents an application error
type AppError struct {
	Code    ErrorCode
	Message string
	Err     error // Internal error (not exposed to client)
}

// Error implements the error interface
func (e *AppError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Message
}

// Unwrap returns the underlying error
func (e *AppError) Unwrap() error {
	return e.Err
}

// NewNotFoundError creates a new not found error
func NewNotFoundError(resource string, id string) *AppError {
	return &AppError{
		Code:    ErrorCodeNotFound,
		Message: fmt.Sprintf("%s not found: %s", resource, id),
	}
}

// NewInvalidInputError creates a new invalid input error
func NewInvalidInputError(message string) *AppError {
	return &AppError{
		Code:    ErrorCodeInvalidInput,
		Message: message,
	}
}

// NewInternalError creates a new internal error
// The internal error is logged but not exposed to the client
func NewInternalError(message string, err error) *AppError {
	// Log the internal error
	log.Printf("Internal error: %s: %v", message, err)
	return &AppError{
		Code:    ErrorCodeInternal,
		Message: message,
		Err:     err,
	}
}

// NewConflictError creates a new conflict error
func NewConflictError(message string) *AppError {
	return &AppError{
		Code:    ErrorCodeConflict,
		Message: message,
	}
}

// NewUnauthorizedError creates a new unauthorized error
func NewUnauthorizedError(message string) *AppError {
	return &AppError{
		Code:    ErrorCodeUnauthorized,
		Message: message,
	}
}

// WrapError wraps an existing error as an AppError
func WrapError(err error, code ErrorCode, message string) *AppError {
	if err == nil {
		return nil
	}
	return &AppError{
		Code:    code,
		Message: message,
		Err:     err,
	}
}

// IsAppError checks if an error is an AppError
func IsAppError(err error) bool {
	_, ok := err.(*AppError)
	return ok
}

// ToAppError converts an error to AppError if it isn't already
func ToAppError(err error, code ErrorCode, message string) *AppError {
	if err == nil {
		return nil
	}
	if appErr, ok := err.(*AppError); ok {
		return appErr
	}
	return WrapError(err, code, message)
}

// Response represents an error response to be sent to the client
type Response struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

// ToResponse converts an AppError to a Response
// Internal errors are not exposed - only generic messages are returned
func ToResponse(err error) Response {
	if err == nil {
		return Response{
			Error: "An unexpected error occurred",
			Code:  string(ErrorCodeInternal),
		}
	}

	appErr, ok := err.(*AppError)
	if !ok {
		// Unknown error - don't expose internal details
		log.Printf("Unknown error: %v", err)
		return Response{
			Error: "An unexpected error occurred",
			Code:  string(ErrorCodeInternal),
		}
	}

	// For internal errors, don't expose the underlying error
	if appErr.Code == ErrorCodeInternal {
		return Response{
			Error: "An internal error occurred",
			Code:  string(appErr.Code),
		}
	}

	// For other errors, return the message
	return Response{
		Error: appErr.Message,
		Code:  string(appErr.Code),
	}
}

// HTTPStatus returns the HTTP status code for an error
func HTTPStatus(err error) int {
	if err == nil {
		return 200
	}

	appErr, ok := err.(*AppError)
	if !ok {
		return 500
	}

	switch appErr.Code {
	case ErrorCodeNotFound:
		return 404
	case ErrorCodeInvalidInput:
		return 400
	case ErrorCodeConflict:
		return 409
	case ErrorCodeUnauthorized:
		return 401
	case ErrorCodeInternal:
		return 500
	default:
		return 500
	}
}

// Helper function to check if error is a standard library error
var (
	ErrNotFound = errors.New("not found")
)
