package apperror

import (
	"errors"
	"fmt"
)

type Kind string

const (
	KindValidation   Kind = "validation"
	KindUnauthorized Kind = "unauthorized"
	KindForbidden    Kind = "forbidden"
	KindNotFound     Kind = "not_found"
	KindConflict     Kind = "conflict"
	KindUnavailable  Kind = "unavailable"
	KindInternal     Kind = "internal"
)

type Error struct {
	Kind    Kind
	Code    string
	Message string
	Cause   error
	Fields  map[string]string
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error { return e.Cause }

func New(kind Kind, code, message string) *Error {
	return &Error{Kind: kind, Code: code, Message: message}
}

func Wrap(kind Kind, code, message string, cause error) *Error {
	if cause == nil {
		return New(kind, code, message)
	}
	return &Error{Kind: kind, Code: code, Message: message, Cause: cause}
}

func WithFields(err error, fields map[string]string) error {
	var target *Error
	if !errors.As(err, &target) {
		return err
	}
	copyErr := *target
	copyErr.Fields = make(map[string]string, len(fields))
	for key, value := range fields {
		copyErr.Fields[key] = value
	}
	return &copyErr
}

func KindOf(err error) Kind {
	var target *Error
	if errors.As(err, &target) {
		return target.Kind
	}
	return KindInternal
}

func CodeOf(err error) string {
	var target *Error
	if errors.As(err, &target) && target.Code != "" {
		return target.Code
	}
	return "internal_error"
}

func PublicMessage(err error) string {
	var target *Error
	if errors.As(err, &target) && target.Message != "" {
		return target.Message
	}
	return "the service could not complete the request"
}

func FieldsOf(err error) map[string]string {
	var target *Error
	if !errors.As(err, &target) || len(target.Fields) == 0 {
		return nil
	}
	result := make(map[string]string, len(target.Fields))
	for key, value := range target.Fields {
		result[key] = value
	}
	return result
}

var (
	ErrCanceled = New(KindUnavailable, "request_canceled", "the operation was canceled")
	ErrDeadline = New(KindUnavailable, "deadline_exceeded", "the operation exceeded its deadline")
)
