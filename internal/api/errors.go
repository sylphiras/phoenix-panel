// Package api holds the building blocks shared by the Pterodactyl-compatible
// HTTP APIs: the error format, the Fractal response format, request parsing,
// validation, filtering and pagination.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
)

// Error is an HTTP error rendered the way Pterodactyl's exception handler
// renders it:
//
//	{"errors":[{"code":"NotFoundHttpException","status":"404","detail":"..."}]}
type Error struct {
	Status  int
	Code    string
	Detail  string
	Meta    any
	Headers map[string]string
	// Extra holds additional error objects (validation errors carry one per
	// failed rule).
	Extra []ErrorObject
}

// ErrorObject is one entry of the "errors" array.
type ErrorObject struct {
	Code   string `json:"code"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	Meta   any    `json:"meta,omitempty"`
}

func (e *Error) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Detail) }

// Objects returns the error as entries of the "errors" array.
func (e *Error) Objects() []ErrorObject {
	if len(e.Extra) > 0 {
		return e.Extra
	}
	return []ErrorObject{{Code: e.Code, Status: strconv.Itoa(e.Status), Detail: e.Detail, Meta: e.Meta}}
}

// NewError builds an Error.
func NewError(status int, code, detail string) *Error {
	return &Error{Status: status, Code: code, Detail: detail}
}

// Common errors, with the exception names and messages Laravel and
// Symfony use.
var (
	ErrNotFound        = NewError(http.StatusNotFound, "NotFoundHttpException", "The requested resource could not be found on the server.")
	ErrUnauthenticated = NewError(http.StatusUnauthorized, "AuthenticationException", "Unauthenticated.")
	ErrUnauthorized    = NewError(http.StatusForbidden, "AccessDeniedHttpException", "This action is unauthorized.")
	ErrTwoFactorNeeded = NewError(http.StatusBadRequest, "TwoFactorAuthRequiredException", "Two-factor authentication is required on this account in order to access this endpoint.")
	ErrTooManyRequests = NewError(http.StatusTooManyRequests, "ThrottleRequestsException", "Too Many Attempts.")
)

// Forbidden is an AccessDeniedHttpException with a message.
func Forbidden(detail string) *Error {
	return NewError(http.StatusForbidden, "AccessDeniedHttpException", detail)
}

// BadRequest is a BadRequestHttpException with a message.
func BadRequest(detail string) *Error {
	return NewError(http.StatusBadRequest, "BadRequestHttpException", detail)
}

// Conflict is a ConflictHttpException with a message.
func Conflict(detail string) *Error {
	return NewError(http.StatusConflict, "ConflictHttpException", detail)
}

// Display is one of Pterodactyl's DisplayException subclasses: a message
// meant for the user, sent with HTTP 400. code is the exception class name,
// such as "DisplayException" or "HasActiveServersException".
func Display(code, detail string) *Error {
	return NewError(http.StatusBadRequest, code, detail)
}

// RouteNotFound mirrors Symfony's message for an unknown route.
func RouteNotFound(path string) *Error {
	if len(path) > 0 && path[0] == '/' {
		path = path[1:]
	}
	return NewError(http.StatusNotFound, "NotFoundHttpException", fmt.Sprintf("The route %s could not be found.", path))
}

const genericDetail = "An unexpected error was encountered while processing this request, please try again."

// WriteError renders err. Errors that are not *Error become a generic 500
// and are logged, so internal details never reach the client.
func WriteError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	var e *Error
	if !errors.As(err, &e) {
		if log != nil {
			log.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		}
		e = NewError(http.StatusInternalServerError, "HttpException", genericDetail)
		// Laravel reports the exception class name; we don't expose ours.
		e.Code = "Exception"
	}
	for k, v := range e.Headers {
		w.Header().Set(k, v)
	}
	WriteJSON(w, e.Status, map[string]any{"errors": e.Objects()})
}

// WriteJSON writes v as JSON with the given status. Slashes and unicode are
// not escaped, matching Laravel's JSON responses closely enough for clients.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// NoContent writes an empty 204 response.
func NoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

// HandlerFunc is an HTTP handler that returns an error instead of writing it.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Wrap turns a HandlerFunc into an http.HandlerFunc that renders errors.
func Wrap(log *slog.Logger, h HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			WriteError(w, r, log, err)
		}
	}
}

// ValidationMeta is the meta block of a validation error, in Pterodactyl's
// key order.
type ValidationMeta struct {
	SourceField string `json:"source_field"`
	Rule        string `json:"rule"`
}
