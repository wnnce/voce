package errcode

import (
	"net/http"
	"time"
)

// ServerError is Voce's unified HTTP/business error model.
// It natively satisfies huma.StatusError and huma.ContentTypeFilter so Huma
// writes errors directly in Voce's JSON Result envelope without adapters.
type ServerError struct {
	Status    int      `json:"-"`
	Code      int      `json:"code" doc:"Business status code, typically matching the HTTP status code."`
	Message   string   `json:"message" doc:"Human-readable error message."`
	Timestamp int64    `json:"timestamp,omitempty" doc:"Server processing timestamp in milliseconds."`
	Errors    []string `json:"errors,omitempty" doc:"Validation or detail messages when available."`
}

func (s *ServerError) Error() string {
	return s.Message
}

func (s *ServerError) GetStatus() int {
	if s.Status == 0 {
		return http.StatusInternalServerError
	}
	return s.Status
}

func (s *ServerError) ContentType(_ string) string {
	return "application/json"
}

func New(status int, code int, message string) *ServerError {
	return &ServerError{
		Status:    status,
		Code:      code,
		Message:   message,
		Timestamp: time.Now().UnixMilli(),
	}
}

func NewWithErrors(status int, code int, message string, details []string) *ServerError {
	return &ServerError{
		Status:    status,
		Code:      code,
		Message:   message,
		Timestamp: time.Now().UnixMilli(),
		Errors:    details,
	}
}

func NewBadRequest(msg string) *ServerError {
	return New(http.StatusBadRequest, http.StatusBadRequest, msg)
}

func NewNotFound(msg string) *ServerError {
	return New(http.StatusNotFound, http.StatusNotFound, msg)
}

func NewConflict(msg string) *ServerError {
	return New(http.StatusConflict, http.StatusConflict, msg)
}

func NewInternal(msg string) *ServerError {
	return New(http.StatusInternalServerError, http.StatusInternalServerError, msg)
}
