package httpx

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/wnnce/voce/internal/errcode"
	"github.com/wnnce/voce/pkg/result"
)

func init() {
	huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
		details := make([]string, 0, len(errs))
		for _, err := range errs {
			if err != nil {
				details = append(details, err.Error())
			}
		}
		if status == http.StatusInternalServerError && msg == "unexpected error occurred" && len(details) == 1 {
			return errcode.New(status, status, details[0])
		}
		return errcode.NewWithErrors(status, status, msg, details)
	}
}

// Response wraps a typed Result envelope as a Huma HTTP response body.
type Response[T any] struct {
	Body *result.Result[T]
}

// OK builds a 200 OK Huma response with a typed Result data payload.
func OK[T any](data T) *Response[T] {
	return &Response[T]{Body: result.SuccessData(data)}
}

// EmptyResponse wraps an empty Result envelope (no data payload).
type EmptyResponse struct {
	Body *result.Result[any]
}

// OKEmpty builds a 200 OK Huma response without a data payload.
func OKEmpty() *EmptyResponse {
	return &EmptyResponse{Body: result.Success()}
}

// NewOpenAPI mounts a Huma v2 OpenAPI 3.1 API onto an existing chi router.
// It exposes /openapi.json, /openapi.yaml, /schemas/{name}.json, and /docs (Scalar UI).
func NewOpenAPI(router chi.Router, title, version, description string) huma.API {
	cfg := huma.DefaultConfig(title, version)
	cfg.OpenAPI.Info.Description = description
	cfg.DocsRenderer = huma.DocsRendererScalar
	return humachi.New(router, cfg)
}
