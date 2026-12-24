package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lesismal/nbio/nbhttp/websocket"
	"github.com/wnnce/voce/internal/errcode"
	"github.com/wnnce/voce/internal/protocol"
	"github.com/wnnce/voce/pkg/httpx"
	"github.com/wnnce/voce/pkg/result"
)

// Handler handles incoming control-plane HTTP requests and WebSocket upgrades
// from clients and backend machines.
type Handler struct {
	mm *MachineManager
	sm *SessionManager
}

func NewHandler(mm *MachineManager, sm *SessionManager) *Handler {
	return &Handler{mm: mm, sm: sm}
}

type StateResponse struct {
	Machines          int               `json:"machines" doc:"Total registered machines."`
	ActiveMachines    int               `json:"active_machines" doc:"Machines currently in active state."`
	ClientConnections int64             `json:"client_connections" doc:"Active realtime client WebSocket connections."`
	Sessions          int64             `json:"sessions" doc:"Total sessions tracked by the gateway."`
	MachineStates     []MachineSnapshot `json:"machine_states" doc:"Per-machine health and connection pool snapshots."`
}

func (h *Handler) State() StateResponse {
	machines := make([]MachineSnapshot, 0)
	activeMachines := 0
	h.mm.RangeMachines(func(_ string, machine *Machine) bool {
		if machine.State() == MachineStateActive {
			activeMachines++
		}
		machines = append(machines, machine.Snapshot())
		return true
	})
	return StateResponse{
		Machines:          len(machines),
		ActiveMachines:    activeMachines,
		ClientConnections: clientConnections.Load(),
		Sessions:          h.sm.Count(),
		MachineStates:     machines,
	}
}

// ForwardToAny sends a control-plane JSON request to any active machine and decodes Result[T].
func ForwardToAny[T any](ctx context.Context, h *Handler, method, path string, reqBody any) (T, error) {
	var zero T
	machine := h.mm.Random()
	if machine == nil {
		return zero, errcode.New(http.StatusServiceUnavailable, http.StatusServiceUnavailable, "no active machines")
	}
	return forwardMachineJSON[T](ctx, machine, method, path, reqBody)
}

// CreateSession selects the least-loaded machine, creates a session there, and binds it on the gateway.
func (h *Handler) CreateSession(ctx context.Context, reqBody any) (string, error) {
	machine := h.mm.LeastSessions()
	if machine == nil {
		return "", errcode.New(http.StatusServiceUnavailable, http.StatusServiceUnavailable, "no active machines")
	}

	data, err := forwardMachineJSON[map[string]string](ctx, machine, http.MethodPost, "/sessions", reqBody)
	if err != nil {
		return "", err
	}

	sid := data["session_id"]
	key, err := protocol.ParseSessionKey(sid)
	if err != nil {
		return "", errcode.New(http.StatusBadGateway, http.StatusBadGateway, "invalid machine session id")
	}

	binding, ok := machine.Pool.TryBind(key)
	if !ok {
		h.deleteMachineSession(machine, key)
		return "", errcode.New(http.StatusServiceUnavailable, http.StatusServiceUnavailable, "machine data link unavailable")
	}

	session := NewSession(key, binding, machine)
	h.sm.Store(session)
	machine.AddSession(key)
	slog.Info("session registered on gateway", "id", sid, "machine", machine.ID, "addr", machine.Address())
	return sid, nil
}

// SessionHealth forwards a session health query to the machine owning the session.
func SessionHealth[T any](ctx context.Context, h *Handler, id string) (T, error) {
	var zero T
	session, err := h.lookupSession(id)
	if err != nil {
		return zero, err
	}
	return forwardMachineJSON[T](ctx, session.machine, http.MethodGet, "/sessions/health/"+id, nil)
}

// RenewSession forwards a session renewal to the owning machine and updates gateway activity time.
func (h *Handler) RenewSession(ctx context.Context, id string) error {
	session, err := h.lookupSession(id)
	if err != nil {
		return err
	}
	if _, err = forwardMachineJSON[any](ctx, session.machine, http.MethodPost, "/sessions/renew/"+id, nil); err != nil {
		return err
	}
	session.lastActiveAt.Store(time.Now().UnixMilli())
	return nil
}

// DeleteSession forwards a session deletion to the owning machine and removes gateway state.
func (h *Handler) DeleteSession(ctx context.Context, id string) error {
	session, err := h.lookupSession(id)
	if err != nil {
		return err
	}
	if _, err = forwardMachineJSON[any](ctx, session.machine, http.MethodDelete, "/sessions/"+id, nil); err != nil {
		return err
	}
	h.sm.Delete(session.key)
	slog.Info("session deleted manually", "sessionID", id)
	return nil
}

func (h *Handler) HandleRegister(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	id := q.Get("id")
	if id == "" {
		id = uuid.New().String()
	}
	host := q.Get("host")
	if host == "" {
		host = httpx.ClientIP(r)
	}
	port := defaultMachinePort
	if portStr := q.Get("port"); portStr != "" {
		p, err := strconv.Atoi(portStr)
		if err != nil {
			return errcode.NewBadRequest("invalid port")
		}
		port = p
	}
	slog.Info("handling machine register request", "id", id, "host", host, "port", port)
	machine, err := h.mm.AcquireMachine(id, host, port)
	if err != nil {
		slog.Error("failed to acquire/register machine", "id", id, "error", err)
		return err
	}
	upgrader := websocket.NewUpgrader()
	upgrader.OnOpen(machine.OnOpen)
	upgrader.SetPongHandler(machine.OnPong)
	upgrader.OnMessage(machine.OnMessage)
	upgrader.OnClose(machine.OnClose)
	if _, err = upgrader.Upgrade(w, r, nil); err != nil {
		slog.Error("upgrade machine control socket failed", "id", id, "error", err)
		return errcode.NewInternal(err.Error())
	}
	slog.Info("machine control socket upgraded successfully", "id", id, "addr", machine.Address())
	return nil
}

func (h *Handler) HandleRealtime(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	session, err := h.lookupSession(id)
	if err != nil {
		return err
	}
	if !session.Acquire() {
		return errcode.NewConflict("session is already connected")
	}

	upgrader := websocket.NewUpgrader()
	upgrader.OnOpen(session.OnClientOpen)
	upgrader.OnMessage(session.OnClientMessage)
	upgrader.OnClose(session.OnClientClose)
	upgrader.SetPingHandler(session.OnClientPing)
	if _, err = upgrader.Upgrade(w, r, nil); err != nil {
		session.Release()
		slog.Error("upgrade realtime client socket failed", "session", id, "error", err)
		return errcode.NewInternal(err.Error())
	}
	slog.Info("realtime client socket upgraded successfully", "session", id)
	return nil
}

func (h *Handler) WebHandler(w http.ResponseWriter, r *http.Request) {
	httpx.WebHandler(w, r)
}

func (h *Handler) lookupSession(id string) (*Session, error) {
	key, err := protocol.ParseSessionKey(id)
	if err != nil {
		return nil, errcode.NewBadRequest("invalid session id")
	}
	session, ok := h.sm.Load(key)
	if !ok {
		return nil, errcode.NewNotFound("session not found")
	}
	return session, nil
}

func forwardMachineJSON[T any](ctx context.Context, machine *Machine, method, path string, reqBody any) (T, error) {
	var zero T

	var bodyReader io.Reader
	if reqBody != nil {
		encoded, err := json.Marshal(reqBody)
		if err != nil {
			return zero, errcode.NewBadRequest("failed to encode request body: " + err.Error())
		}
		bodyReader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, "http://"+machine.Address()+path, bodyReader)
	if err != nil {
		return zero, errcode.NewInternal(err.Error())
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return zero, errcode.NewInternal(err.Error())
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return zero, errcode.NewInternal(err.Error())
	}

	if resp.StatusCode != http.StatusOK {
		return zero, decodeMachineError(resp.StatusCode, raw)
	}

	var envelope result.Result[T]
	if err = json.Unmarshal(raw, &envelope); err != nil {
		return zero, errcode.New(http.StatusBadGateway, http.StatusBadGateway, "invalid machine response")
	}
	return envelope.Data, nil
}

func decodeMachineError(status int, body []byte) error {
	var srvErr errcode.ServerError
	if err := json.Unmarshal(body, &srvErr); err == nil && srvErr.Message != "" {
		srvErr.Status = status
		if srvErr.Code == 0 {
			srvErr.Code = status
		}
		if srvErr.Timestamp == 0 {
			srvErr.Timestamp = time.Now().UnixMilli()
		}
		return &srvErr
	}
	msg := strings.TrimSpace(string(body))
	if msg == "" {
		msg = http.StatusText(status)
	}
	return errcode.New(status, status, msg)
}

func (h *Handler) deleteMachineSession(machine *Machine, key protocol.SessionKey) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete,
		"http://"+machine.Address()+"/sessions/"+key.String(), nil)
	if err != nil {
		slog.Error("failed to create machine session cleanup request", "session", key, "error", err)
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Error("failed to clean up machine session", "session", key, "error", err)
		return
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}
