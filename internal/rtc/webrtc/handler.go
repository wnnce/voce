package webrtc

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/wnnce/voce/internal/engine"
	"github.com/wnnce/voce/internal/errcode"
	"github.com/wnnce/voce/internal/protocol"
	"github.com/wnnce/voce/pkg/httpx"
)

// Handler exposes WebRTC session attach over HTTP.
type Handler struct {
	sm  *engine.SessionManager
	rtc *Service
}

func NewHandler(sm *engine.SessionManager, service *Service) *Handler {
	return &Handler{sm: sm, rtc: service}
}

type ProviderView struct {
	Name string `json:"name" doc:"Provider routing key (e.g. wtn, cloudflare)."`
	Metadata
}

type ProvidersResponse struct {
	Default   string         `json:"default" doc:"Default WebRTC provider name."`
	Providers []ProviderView `json:"providers" doc:"Registered WebRTC signaling providers."`
}

type AttachRequestBody struct {
	Provider string `json:"provider,omitempty" doc:"Optional provider name override."`
}

type AttachInput struct {
	ID       string             `path:"id" doc:"Session identifier (UUID)."`
	Provider string             `query:"provider" doc:"Optional WebRTC provider name."`
	Body     *AttachRequestBody `required:"false"`
}

type AttachWithProviderInput struct {
	ID       string `path:"id" doc:"Session identifier (UUID)."`
	Provider string `path:"provider" doc:"WebRTC provider name (e.g. wtn, cloudflare)."`
}

// Providers lists all registered WebRTC signaling providers and the default provider.
func (h *Handler) Providers(_ context.Context, _ *struct{}) (*httpx.Response[ProvidersResponse], error) {
	providers := h.rtc.Registry().List()
	views := make([]ProviderView, 0, len(providers))
	for _, p := range providers {
		views = append(views, ProviderView{
			Name:     p.Name(),
			Metadata: p.Metadata(),
		})
	}
	return httpx.OK(ProvidersResponse{
		Default:   h.rtc.Registry().Default(),
		Providers: views,
	}), nil
}

// Attach negotiates or returns WebRTC credentials for one session.
// Provider can be specified via query param ?provider=..., JSON body {"provider": "..."}, or omitted for default.
func (h *Handler) Attach(ctx context.Context, input *AttachInput) (*httpx.Response[any], error) {
	provider := input.Provider
	if provider == "" && input.Body != nil {
		provider = input.Body.Provider
	}
	return h.attach(ctx, input.ID, provider)
}

// AttachWithProvider negotiates or returns WebRTC credentials using the provider specified in the URL path.
func (h *Handler) AttachWithProvider(ctx context.Context, input *AttachWithProviderInput) (*httpx.Response[any], error) {
	return h.attach(ctx, input.ID, input.Provider)
}

func (h *Handler) attach(ctx context.Context, sessionID, provider string) (*httpx.Response[any], error) {
	sessionKey, err := protocol.ParseSessionKey(sessionID)
	if err != nil {
		return nil, errcode.NewBadRequest("invalid session id")
	}
	session, ok := h.sm.LoadSession(sessionKey)
	if !ok {
		return nil, errcode.NewNotFound("Session not found")
	}
	switch session.Workflow.State() {
	case engine.WorkflowStateRunning, engine.WorkflowStatePaused:
	default:
		return nil, errcode.NewBadRequest("Session is not available")
	}

	credentials, err := h.rtc.Attach(ctx, session, provider)
	if err != nil {
		slog.ErrorContext(ctx, "webrtc session attach failed",
			"session_id", sessionID,
			"provider", provider,
			"error", err,
		)
		return nil, attachError(err)
	}
	return httpx.OK(credentials), nil
}

func (h *Handler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-webrtc-providers",
		Method:      http.MethodGet,
		Path:        "/webrtc/providers",
		Summary:     "List WebRTC providers",
		Description: "Returns all registered WebRTC signaling providers and the default provider.",
		Tags:        []string{"RTC"},
	}, h.Providers)

	huma.Register(api, huma.Operation{
		OperationID: "attach-webrtc",
		Method:      http.MethodPost,
		Path:        "/webrtc/{id}",
		Summary:     "Attach session via WebRTC",
		//nolint:lll // OpenAPI endpoint description
		Description: "Negotiates or returns WebRTC credentials for an existing session. Provider can be passed via query parameter, JSON body, or omitted to use the default provider.",
		Tags:        []string{"RTC"},
	}, h.Attach)

	huma.Register(api, huma.Operation{
		OperationID: "attach-webrtc-with-provider",
		Method:      http.MethodPost,
		Path:        "/webrtc/{id}/{provider}",
		Summary:     "Attach session via specified WebRTC provider",
		Description: "Negotiates or returns WebRTC credentials for an existing session using the provider specified in the URL path.",
		Tags:        []string{"RTC"},
	}, h.AttachWithProvider)
}

func attachError(err error) error {
	switch {
	case errors.Is(err, ErrServiceClosed):
		return errcode.New(http.StatusServiceUnavailable, http.StatusServiceUnavailable, "WebRTC service is closed")
	case errors.Is(err, ErrChannelOpen), errors.Is(err, ErrNegotiationFailed):
		return errcode.New(http.StatusBadGateway, http.StatusBadGateway, "WebRTC signaling negotiation failed")
	case errors.Is(err, ErrBusy):
		return errcode.NewConflict("Session is busy")
	case errors.Is(err, ErrStaleSession):
		return errcode.NewConflict("Session was replaced")
	case errors.Is(err, ErrInvalidSession):
		return errcode.NewBadRequest("Invalid session")
	case errors.Is(err, ErrInvalidConfig):
		return errcode.NewBadRequest("Invalid WebRTC configuration")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return errcode.NewNotFound("WebRTC session canceled")
	default:
		return errcode.NewInternal("Internal server error")
	}
}
