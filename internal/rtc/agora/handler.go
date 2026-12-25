package agora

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

// Handler exposes Agora session attach over HTTP. It lives next to the service
// it serves, so the cgo dependency stays out of the shared handler package.
type Handler struct {
	sm  *engine.SessionManager
	rtc *Service
}

func NewHandler(sm *engine.SessionManager, service *Service) *Handler {
	return &Handler{sm: sm, rtc: service}
}

type AttachInput struct {
	ID string `path:"id" doc:"Session identifier (UUID)."`
}

type AttachResponse struct {
	AppID    string `json:"app_id" doc:"Agora App ID."`
	Channel  string `json:"channel" doc:"Agora RTC/RTM channel name derived from the session key."`
	UID      string `json:"uid" doc:"Server-issued client account/UID to join the channel."`
	RTCToken string `json:"rtc_token" doc:"Token for joining the Agora RTC channel."`
	RTMToken string `json:"rtm_token" doc:"Token for logging into Agora RTM."`
	ExpireAt int64  `json:"expire_at" doc:"Credential expiration time in Unix seconds."`
}

// Attach returns the Agora credentials for one session. Attaching twice returns
// the same binding's credentials until they expire.
func (h *Handler) Attach(ctx context.Context, input *AttachInput) (*httpx.Response[AttachResponse], error) {
	sessionKey, err := protocol.ParseSessionKey(input.ID)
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

	credentials, err := h.rtc.Attach(ctx, session)
	if err != nil {
		slog.ErrorContext(ctx, "agora session attach failed",
			"session_id", input.ID,
			"error", err,
		)
		return nil, attachError(err)
	}
	return httpx.OK(AttachResponse{
		AppID:    credentials.AppID,
		Channel:  credentials.Channel,
		UID:      credentials.UID,
		RTCToken: credentials.RTCToken,
		RTMToken: credentials.RTMToken,
		ExpireAt: credentials.ExpireAt.Unix(),
	}), nil
}

func (h *Handler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "attach-agora",
		Method:      http.MethodPost,
		Path:        "/agora/{id}",
		Summary:     "Attach session to Agora RTC/RTM",
		//nolint:lll // OpenAPI endpoint description
		Description: "Issues Agora RTC and RTM credentials for an existing session (standalone mode only). Idempotent until credential expiration.",
		Tags:        []string{"RTC"},
	}, h.Attach)
}

// attachError maps attach failures onto the HTTP contract so a client can
// tell "retry later" apart from "this session is unusable".
func attachError(err error) error {
	switch {
	case errors.Is(err, ErrServiceClosed):
		return errcode.New(http.StatusServiceUnavailable, http.StatusServiceUnavailable, "Agora service is closed")
	case errors.Is(err, ErrEngineInit):
		return errcode.New(http.StatusServiceUnavailable, http.StatusServiceUnavailable, "Agora engine initialization failed")
	case errors.Is(err, ErrChannelOpen):
		return errcode.New(http.StatusBadGateway, http.StatusBadGateway, "Agora channel cannot be opened")
	case errors.Is(err, ErrBusy):
		return errcode.NewConflict("Session is busy")
	case errors.Is(err, ErrStaleSession):
		return errcode.NewConflict("Session was replaced")
	case errors.Is(err, ErrInvalidSession):
		return errcode.NewBadRequest("Invalid session")
	case errors.Is(err, ErrInvalidConfig):
		return errcode.NewBadRequest("Invalid Agora configuration")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return errcode.NewNotFound("Agora session canceled")
	default:
		return errcode.NewInternal("Internal server error")
	}
}
