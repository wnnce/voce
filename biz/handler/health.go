package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/wnnce/voce/pkg/httpx"
)

func Health(_ context.Context, _ *struct{}) (*httpx.EmptyResponse, error) {
	return httpx.OKEmpty(), nil
}

// RegisterHealthRoute registers the process health check endpoint on a Huma API.
func RegisterHealthRoute(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "health-check",
		Method:      http.MethodGet,
		Path:        "/health",
		Summary:     "Health check",
		Description: "Returns process liveness status.",
		Tags:        []string{"System"},
	}, Health)
}
