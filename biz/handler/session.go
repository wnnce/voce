package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/wnnce/voce/internal/engine"
	"github.com/wnnce/voce/internal/errcode"
	"github.com/wnnce/voce/internal/machine"
	"github.com/wnnce/voce/internal/metadata"
	"github.com/wnnce/voce/internal/protocol"
	"github.com/wnnce/voce/pkg/httpx"
)

type SessionHandler struct {
	sm *engine.SessionManager
	cm *machine.ConnectionManager
}

func NewGatewaySessionHandler(sm *engine.SessionManager, cm *machine.ConnectionManager) *SessionHandler {
	return &SessionHandler{
		sm: sm,
		cm: cm,
	}
}

func NewStandaloneSessionHandler(sm *engine.SessionManager) *SessionHandler {
	return &SessionHandler{sm: sm}
}

type SessionMetadata struct {
	Language   string `json:"language,omitempty" doc:"Client language tag."`
	Timezone   string `json:"timezone,omitempty" doc:"Client timezone."`
	DeviceCode string `json:"device_code,omitempty" doc:"Client device identifier."`
	IP         string `json:"ip,omitempty" doc:"Client IP address."`
	UserAgent  string `json:"user_agent,omitempty" doc:"Client User-Agent string."`
}

type CreateSessionRequest struct {
	Name       string                     `json:"name" minLength:"1" doc:"Target workflow name (not workflow ID)."`
	Metadata   *SessionMetadata           `json:"metadata,omitempty" doc:"Optional client metadata."`
	Properties map[string]json.RawMessage `json:"properties,omitempty" doc:"Dynamic per-node configuration overrides keyed by node ID."`
}

type CreateSessionResponse struct {
	SessionID string `json:"session_id" doc:"Created session identifier."`
}

type HealthResponse struct {
	ActiveTime int64     `json:"active_time" doc:"Last activity timestamp in milliseconds."`
	State      string    `json:"state" enum:"pending,starting,running,paused,stopped" doc:"Current workflow runtime state."`
	CreatedAt  time.Time `json:"created_at" doc:"Session creation timestamp."`
}

type CreateSessionInput struct {
	Body CreateSessionRequest
}

type SessionIDInput struct {
	ID string `path:"id" doc:"Session identifier (UUID)."`
}

func (h *SessionHandler) Create(_ context.Context, input *CreateSessionInput) (*httpx.Response[CreateSessionResponse], error) {
	sessionKey := protocol.NewSessionKey()
	sessionID := sessionKey.String()
	sessionCtx := context.WithValue(h.sm.Context(), metadata.ContextTraceKey, sessionID)
	session, err := h.sm.CreateSession(sessionCtx, sessionKey, input.Body.Name, input.Body.Properties)
	if err != nil {
		return nil, err
	}
	if h.cm != nil {
		if err := h.attachPoolWriter(session); err != nil {
			h.sm.RemoveSession(sessionKey)
			return nil, err
		}
	}
	return httpx.OK(CreateSessionResponse{SessionID: sessionID}), nil
}

func (h *SessionHandler) Health(_ context.Context, input *SessionIDInput) (*httpx.Response[HealthResponse], error) {
	sessionKey, err := protocol.ParseSessionKey(input.ID)
	if err != nil {
		return nil, errcode.NewBadRequest("invalid session id")
	}
	session, ok := h.sm.LoadSession(sessionKey)
	if !ok {
		return nil, errcode.NewNotFound("Session not found")
	}
	var state string
	switch session.Workflow.State() {
	case engine.WorkflowStatePending:
		state = "pending"
	case engine.WorkflowStateStarting:
		state = "starting"
	case engine.WorkflowStateRunning:
		state = "running"
	case engine.WorkflowStatePaused:
		state = "paused"
	case engine.WorkflowStateStopped:
		state = "stopped"
	}
	return httpx.OK(HealthResponse{
		ActiveTime: session.LastActive.Load(),
		State:      state,
		CreatedAt:  session.CreatedAt,
	}), nil
}

func (h *SessionHandler) Renew(_ context.Context, input *SessionIDInput) (*httpx.EmptyResponse, error) {
	sessionKey, err := protocol.ParseSessionKey(input.ID)
	if err != nil {
		return nil, errcode.NewBadRequest("invalid session id")
	}
	session, ok := h.sm.LoadSession(sessionKey)
	if !ok {
		return nil, errcode.NewNotFound("Session not found")
	}
	session.UpdateActivity()
	return httpx.OKEmpty(), nil
}

func (h *SessionHandler) Delete(_ context.Context, input *SessionIDInput) (*httpx.EmptyResponse, error) {
	sessionKey, err := protocol.ParseSessionKey(input.ID)
	if err != nil {
		return nil, errcode.NewBadRequest("invalid session id")
	}
	if _, ok := h.sm.LoadSession(sessionKey); !ok {
		return nil, errcode.NewNotFound("Session not found")
	}
	h.sm.RemoveSession(sessionKey)
	return httpx.OKEmpty(), nil
}

//nolint:dupl // declarative OpenAPI route registrations naturally share structure
func (h *SessionHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "create-session",
		Method:      http.MethodPost,
		Path:        "/sessions",
		Summary:     "Create a workflow session",
		//nolint:lll // OpenAPI endpoint description
		Description: "Instantiates a workflow runtime session and returns its session_id for realtime WebSocket, gRPC, WebRTC, or Agora attachment.",
		Tags:        []string{"Sessions"},
	}, h.Create)

	huma.Register(api, huma.Operation{
		OperationID: "get-session-health",
		Method:      http.MethodGet,
		Path:        "/sessions/health/{id}",
		Summary:     "Get session health",
		Description: "Returns the session's last activity timestamp, workflow state, and creation time.",
		Tags:        []string{"Sessions"},
	}, h.Health)

	huma.Register(api, huma.Operation{
		OperationID: "renew-session",
		Method:      http.MethodPost,
		Path:        "/sessions/renew/{id}",
		Summary:     "Renew an idle session",
		Description: "Refreshes the session's activity timestamp to prevent idle timeout cleanup.",
		Tags:        []string{"Sessions"},
	}, h.Renew)

	huma.Register(api, huma.Operation{
		OperationID: "delete-session",
		Method:      http.MethodDelete,
		Path:        "/sessions/{id}",
		Summary:     "Delete a session",
		Description: "Stops the workflow and removes the session.",
		Tags:        []string{"Sessions"},
	}, h.Delete)
}

// attachPoolWriter routes the session's output through the shared machine
// connection pool. In gateway mode the pool writer, not a client connection,
// is the single consumer of the session's workflow output.
func (h *SessionHandler) attachPoolWriter(session *engine.Session) error {
	lease, err := session.Bind()
	if err != nil {
		return fmt.Errorf("bind session pool writer: %w", err)
	}
	if !session.SetWriter(lease, h.withPacketWriter(session.Workflow.Context(), session.Key)) {
		_ = session.Unbind(lease, false)
		return errors.New("attach session pool writer: writer rejected")
	}
	slog.InfoContext(session.Workflow.Context(), "gateway session pool writer attached", "lease", uint64(lease))
	return nil
}

func (h *SessionHandler) withPacketWriter(ctx context.Context, key protocol.SessionKey) engine.PacketWriter {
	var conn *machine.Connection
	return func(packet *protocol.Packet) error {
		if conn == nil || conn.State() != protocol.ConnectionActive {
			conn = h.cm.Select(key)
		}
		if conn == nil {
			slog.DebugContext(ctx, "dropped workflow packet without active connection")
			return nil
		}
		return conn.Write(key, packet)
	}
}
