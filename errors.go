package hydrogo

import (
	"maps"
	"net/http"
)

// HTTPError is a client-safe 4xx error that hooks and custom handlers may
// return to surface a controlled HTTP status, message, and optional per-field
// validation codes through HydroGo's standard error envelope.
type HTTPError struct {
	Status  int
	Message string
	Fields  map[string]string
}

func (e *HTTPError) Error() string {
	if e == nil || e.Message == "" {
		return "request rejected"
	}
	return e.Message
}

// HTTPStatus returns a clamped 4xx status code (defaulting to 400 Bad Request
// if Status falls outside 400..499).
func (e *HTTPError) HTTPStatus() int {
	if e == nil || e.Status < http.StatusBadRequest || e.Status >= http.StatusInternalServerError {
		return http.StatusBadRequest
	}
	return e.Status
}

// PublicMessage returns the safe, client-facing message.
func (e *HTTPError) PublicMessage() string {
	return e.Error()
}

// ErrorFields returns a defensive copy of any field-level error codes.
func (e *HTTPError) ErrorFields() map[string]string {
	if e == nil || len(e.Fields) == 0 {
		return nil
	}
	return maps.Clone(e.Fields)
}

func newHTTPError(status int, message string, fields map[string]string) *HTTPError {
	if status < http.StatusBadRequest || status >= http.StatusInternalServerError {
		status = http.StatusBadRequest
	}
	var cloned map[string]string
	if len(fields) > 0 {
		cloned = maps.Clone(fields)
	}
	return &HTTPError{Status: status, Message: message, Fields: cloned}
}

// BadRequest returns a 400 Bad Request HTTPError.
func BadRequest(message string) *HTTPError {
	return newHTTPError(http.StatusBadRequest, message, nil)
}

// Unauthorized returns a 401 Unauthorized HTTPError.
func Unauthorized(message string) *HTTPError {
	return newHTTPError(http.StatusUnauthorized, message, nil)
}

// Forbidden returns a 403 Forbidden HTTPError.
func Forbidden(message string) *HTTPError {
	return newHTTPError(http.StatusForbidden, message, nil)
}

// NotFound returns a 404 Not Found HTTPError.
func NotFound(message string) *HTTPError {
	return newHTTPError(http.StatusNotFound, message, nil)
}

// Conflict returns a 409 Conflict HTTPError.
func Conflict(message string) *HTTPError {
	return newHTTPError(http.StatusConflict, message, nil)
}

// Unprocessable returns a 422 Unprocessable Entity HTTPError with optional
// per-field error codes.
func Unprocessable(message string, fields map[string]string) *HTTPError {
	return newHTTPError(http.StatusUnprocessableEntity, message, fields)
}
