package apperror

import (
	"errors"
	"fmt"
)

type AppError struct {
	HTTPCode int               `json:"-"`
	BizCode  string            `json:"code"`
	Message  string            `json:"message"`
	Details  map[string]string `json:"details,omitempty"`

	cause error
}

// WithCause keeps what went wrong for Cause. It is not unwrapped, so callers
// never mistake a hidden database error for an answer of their own.
func (e *AppError) WithCause(err error) *AppError {
	e.cause = err
	return e
}

// Cause is the error behind an AppError, or err itself.
func Cause(err error) error {
	var appErr *AppError
	for errors.As(err, &appErr) && appErr.cause != nil {
		err = appErr.cause
	}
	return err
}

func (e *AppError) Error() string {
	return fmt.Sprintf("[%d] [%s] %s", e.HTTPCode, e.BizCode, e.Message)
}

func (e *AppError) WithDetails(details map[string]string) *AppError {
	e.Details = details
	return e
}

func New(bizCode string, message string) *AppError {
	return &AppError{HTTPCode: HTTPStatus(bizCode), BizCode: bizCode, Message: message}
}

// Unexpected reports an error that is not a business answer: a plain error or
// INTERNAL_ERROR.
func Unexpected(err error) bool {
	if err == nil {
		return false
	}
	var appErr *AppError
	return !errors.As(err, &appErr) || appErr.BizCode == InternalError
}
