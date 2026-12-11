// result.go - Generic Result[T] pattern for extension APIs
package result

import (
	"fmt"
	"strings"
)

// InvalidArgument is the code of a value of the call that the library refuses by its form alone; the CLI gives it exit 2.
const InvalidArgument = "INVALID_ARGUMENT"

type Result[T any] struct {
	Success bool
	Data    T
	Error   *Error
}

type Error struct {
	Code    string
	Message string
	Details interface{}
}

// Ok creates a successful Result with the given data.
func Ok[T any](data T) Result[T] {
	return Result[T]{Success: true, Data: data}
}

// Err creates a failed Result with an error code and message.
func Err[T any](code, message string) Result[T] {
	return Result[T]{
		Success: false,
		Error:   &Error{Code: code, Message: message},
	}
}

// ErrWithDetails creates a failed Result with additional error details.
func ErrWithDetails[T any](code, message string, details interface{}) Result[T] {
	return Result[T]{
		Success: false,
		Error:   &Error{Code: code, Message: message, Details: details},
	}
}

// ErrFrom creates a failed Result that carries the error of another result.
func ErrFrom[T any](e *Error) Result[T] {
	return Result[T]{Success: false, Error: e}
}

// Text renders the error for display, with the details on one line after the message.
func (e *Error) Text() string {
	if e == nil {
		return ""
	}
	if e.Details == nil {
		return e.Message
	}
	details := OneLine(fmt.Sprint(e.Details))
	if details == "" {
		return e.Message
	}
	return e.Message + ": " + details
}

// OneLine joins the non-empty trimmed lines of s with "; ".
func OneLine(s string) string {
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "; ")
}
