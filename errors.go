package auraapimcp

import (
	"errors"
	"fmt"
	"net/http"
)

// APIError is a structured domain error mapped cleanly to both HTTP status codes
// and MCP tool error responses.
type APIError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	return e.Message
}

func BadRequest(code, msg string) *APIError {
	return &APIError{Status: http.StatusBadRequest, Code: code, Message: msg}
}

func Unauthorized(msg string) *APIError {
	if msg == "" {
		msg = "unauthorized"
	}
	return &APIError{Status: http.StatusUnauthorized, Code: "UNAUTHORIZED", Message: msg}
}

func Forbidden(msg string) *APIError {
	if msg == "" {
		msg = "forbidden"
	}
	return &APIError{Status: http.StatusForbidden, Code: "FORBIDDEN", Message: msg}
}

func NotFound(msg string) *APIError {
	if msg == "" {
		msg = "not found"
	}
	return &APIError{Status: http.StatusNotFound, Code: "NOT_FOUND", Message: msg}
}

func Conflict(msg string) *APIError {
	return &APIError{Status: http.StatusConflict, Code: "CONFLICT", Message: msg}
}

func Unprocessable(msg string, details any) *APIError {
	return &APIError{Status: http.StatusUnprocessableEntity, Code: "VALIDATION_ERROR", Message: msg, Details: details}
}

func Internal(msg string) *APIError {
	if msg == "" {
		msg = "internal server error"
	}
	return &APIError{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR", Message: msg}
}

// ErrorEnvelope is the consistent JSON error body returned by REST endpoints.
type ErrorEnvelope struct {
	Error ErrorBody `json:"error"`
}

type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

func mapError(err error) (int, ErrorEnvelope) {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		status := apiErr.Status
		if status < 400 || status > 599 {
			status = http.StatusInternalServerError
		}
		code := apiErr.Code
		if code == "" {
			code = http.StatusText(status)
		}
		return status, ErrorEnvelope{
			Error: ErrorBody{Code: code, Message: apiErr.Message, Details: apiErr.Details},
		}
	}
	return http.StatusInternalServerError, ErrorEnvelope{
		Error: ErrorBody{Code: "INTERNAL_ERROR", Message: err.Error()},
	}
}
