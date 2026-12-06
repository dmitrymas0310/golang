package service

import "errors"

var ErrValidation = errors.New("validation failed")

// ValidationError позволяет клиенту отличить ошибку входных данных от ошибки
// хранилища, сохраняя исходный текст сообщения и причину.
type ValidationError struct {
	Cause error
}

func (e *ValidationError) Error() string { return e.Cause.Error() }

func (e *ValidationError) Unwrap() error { return e.Cause }

func (e *ValidationError) Is(target error) bool { return target == ErrValidation }
