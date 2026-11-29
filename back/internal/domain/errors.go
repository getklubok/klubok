package domain

import (
	"errors"
)

// FailedPreconditionError ошибка не выполнения предварительного условия.
type FailedPreconditionError struct {
	Message string
}

// Error реализует ошибку.
func (e *FailedPreconditionError) Error() string {
	return e.Message
}

// NewFailedPreconditionError создает новую ошибку.
func NewFailedPreconditionError(message string) error {
	return &FailedPreconditionError{Message: message}
}

// IsFailedPreconditionError проверяет, имеет ли ошибка тип FailedPreconditionError.
func IsFailedPreconditionError(err error) bool {
	var e *FailedPreconditionError
	return errors.As(err, &e)
}

// TooManyRequestsError ошибка превышения частоты запросов.
type TooManyRequestsError struct {
	Message string
}

// Error реализует ошибку.
func (e *TooManyRequestsError) Error() string {
	return e.Message
}

// NewTooManyRequestsError создает новую ошибку.
func NewTooManyRequestsError(message string) error {
	return &TooManyRequestsError{Message: message}
}

// IsTooManyRequestsError проверяет, имеет ли ошибка тип TooManyRequestsError.
func IsTooManyRequestsError(err error) bool {
	var e *TooManyRequestsError
	return errors.As(err, &e)
}
