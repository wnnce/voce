package gateway

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/wnnce/voce/biz/handler"
	"github.com/wnnce/voce/internal/engine"
	gw "github.com/wnnce/voce/internal/gateway"
	"github.com/wnnce/voce/pkg/httpx"
)

// RegisterRouter initializes and returns the primary gateway router.
func RegisterRouter(h *gw.Handler, metrics http.Handler) http.Handler {
	r := chi.NewRouter()

	api := httpx.NewOpenAPI(
		r,
		"Voce Gateway API",
		"1.0.0",
		"Gateway control plane and session routing API for Voce.",
	)

	handler.RegisterHealthRoute(api)

	huma.Register(api, huma.Operation{
		OperationID: "gateway-state",
		Method:      http.MethodGet,
		Path:        "/state",
		Summary:     "Get gateway state snapshot",
		Description: "Returns active machine counts, connection pool snapshots, and current gateway session metrics.",
		Tags:        []string{"Gateway"},
	}, func(_ context.Context, _ *struct{}) (*httpx.Response[gw.StateResponse], error) {
		return httpx.OK(h.State()), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-plugins",
		Method:      http.MethodGet,
		Path:        "/plugins",
		Summary:     "List registered plugins",
		Description: "Returns all registered plugins and their configuration schemas from an active backend machine.",
		Tags:        []string{"Plugins"},
	}, func(ctx context.Context, _ *struct{}) (*httpx.Response[[]handler.PluginInfo], error) {
		data, err := gw.ForwardToAny[[]handler.PluginInfo](ctx, h, http.MethodGet, "/plugins", nil)
		if err != nil {
			return nil, err
		}
		return httpx.OK(data), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-workflows",
		Method:      http.MethodGet,
		Path:        "/workflows",
		Summary:     "List workflows",
		Description: "Returns all workflow configurations from an active backend machine.",
		Tags:        []string{"Workflows"},
	}, func(ctx context.Context, _ *struct{}) (*httpx.Response[[]engine.WorkflowConfig], error) {
		data, err := gw.ForwardToAny[[]engine.WorkflowConfig](ctx, h, http.MethodGet, "/workflows", nil)
		if err != nil {
			return nil, err
		}
		return httpx.OK(data), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "save-workflow",
		Method:      http.MethodPost,
		Path:        "/workflows",
		Summary:     "Create or update a workflow",
		Description: "Forwards a workflow configuration to an active backend machine for validation and persistence.",
		Tags:        []string{"Workflows"},
	}, func(ctx context.Context, input *handler.SaveWorkflowInput) (*httpx.Response[engine.WorkflowConfig], error) {
		data, err := gw.ForwardToAny[engine.WorkflowConfig](ctx, h, http.MethodPost, "/workflows", input.Body)
		if err != nil {
			return nil, err
		}
		return httpx.OK(data), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-workflow",
		Method:      http.MethodGet,
		Path:        "/workflows/{id}",
		Summary:     "Get workflow by ID",
		Description: "Returns a single workflow configuration from an active backend machine.",
		Tags:        []string{"Workflows"},
	}, func(ctx context.Context, input *handler.WorkflowIDInput) (*httpx.Response[engine.WorkflowConfig], error) {
		data, err := gw.ForwardToAny[engine.WorkflowConfig](ctx, h, http.MethodGet, "/workflows/"+input.ID, nil)
		if err != nil {
			return nil, err
		}
		return httpx.OK(data), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-workflow",
		Method:      http.MethodDelete,
		Path:        "/workflows/{id}",
		Summary:     "Delete workflow",
		Description: "Deletes a persisted workflow configuration on an active backend machine.",
		Tags:        []string{"Workflows"},
	}, func(ctx context.Context, input *handler.WorkflowIDInput) (*httpx.EmptyResponse, error) {
		if _, err := gw.ForwardToAny[any](ctx, h, http.MethodDelete, "/workflows/"+input.ID, nil); err != nil {
			return nil, err
		}
		return httpx.OKEmpty(), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-session",
		Method:      http.MethodPost,
		Path:        "/sessions",
		Summary:     "Create a workflow session",
		Description: "Selects the least-loaded machine, creates a workflow session, and binds its data link on the gateway.",
		Tags:        []string{"Sessions"},
	}, func(ctx context.Context, input *handler.CreateSessionInput) (*httpx.Response[handler.CreateSessionResponse], error) {
		sid, err := h.CreateSession(ctx, input.Body)
		if err != nil {
			return nil, err
		}
		return httpx.OK(handler.CreateSessionResponse{SessionID: sid}), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-session-health",
		Method:      http.MethodGet,
		Path:        "/sessions/health/{id}",
		Summary:     "Get session health",
		Description: "Returns the session's last activity timestamp, workflow state, and creation time from its owning machine.",
		Tags:        []string{"Sessions"},
	}, func(ctx context.Context, input *handler.SessionIDInput) (*httpx.Response[handler.HealthResponse], error) {
		data, err := gw.SessionHealth[handler.HealthResponse](ctx, h, input.ID)
		if err != nil {
			return nil, err
		}
		return httpx.OK(data), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "renew-session",
		Method:      http.MethodPost,
		Path:        "/sessions/renew/{id}",
		Summary:     "Renew an idle session",
		Description: "Refreshes the session's activity timestamp on both the owning machine and the gateway.",
		Tags:        []string{"Sessions"},
	}, func(ctx context.Context, input *handler.SessionIDInput) (*httpx.EmptyResponse, error) {
		if err := h.RenewSession(ctx, input.ID); err != nil {
			return nil, err
		}
		return httpx.OKEmpty(), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-session",
		Method:      http.MethodDelete,
		Path:        "/sessions/{id}",
		Summary:     "Delete a session",
		Description: "Stops the workflow on the owning machine and releases its gateway binding.",
		Tags:        []string{"Sessions"},
	}, func(ctx context.Context, input *handler.SessionIDInput) (*httpx.EmptyResponse, error) {
		if err := h.DeleteSession(ctx, input.ID); err != nil {
			return nil, err
		}
		return httpx.OKEmpty(), nil
	})

	if metrics != nil {
		r.Handle("/metrics", metrics)
	}
	r.Get("/register", httpx.Wrap(h.HandleRegister))
	r.Get("/realtime/{id}", httpx.Wrap(h.HandleRealtime))
	r.Handle("/*", http.HandlerFunc(h.WebHandler))

	return r
}
