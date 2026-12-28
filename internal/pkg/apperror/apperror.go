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
