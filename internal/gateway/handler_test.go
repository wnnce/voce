package gateway

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wnnce/voce/internal/errcode"
	"github.com/wnnce/voce/internal/protocol"
)

func TestHandlerStateAndNoActiveMachine(t *testing.T) {
	p := newTestConnectionPool(4, 0)
	defer p.Shutdown()
	active := testMachine("active", p, MachineStateActive, 1)
	suspended := testMachine("suspended", p, MachineStateSuspended, 0)
	h := NewHandler(&MachineManager{items: map[string]*Machine{active.ID: active, suspended.ID: suspended}}, newTestSessionManager())

	state := h.State()
	assert.Equal(t, 2, state.Machines)
	assert.Equal(t, 1, state.ActiveMachines)

	h.mm = &MachineManager{items: map[string]*Machine{suspended.ID: suspended}}
	_, err := h.ForwardToAny[any](context.Background(), http.MethodGet, "/plugins", nil)
	serverErr, ok := errors.AsType[*errcode.ServerError](err)
	require.True(t, ok)
	assert.Equal(t, http.StatusServiceUnavailable, serverErr.Status)
}

func TestHandlerSessionLookupAndRegisterValidation(t *testing.T) {
	sm := newTestSessionManager()
	key := testSessionKey(1)
	sm.Store(NewSession(key, nil, nil))
	defer sm.Delete(key)
	h := NewHandler(nil, sm)

	session, err := h.lookupSession(key.String())
	require.NoError(t, err)
	assert.Equal(t, key, session.key)

	_, err = h.lookupSession("invalid")
	require.Error(t, err)
	_, err = h.lookupSession(testSessionKey(2).String())
	require.Error(t, err)

	err = h.HandleRegister(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/register?port=invalid", nil))
	require.Error(t, err)
}

func TestHandlerRealtimeAcquiresSessionBeforeUpgrade(t *testing.T) {
	sm := newTestSessionManager()
	key := testSessionKey(1)
	session := NewSession(key, nil, nil)
	sm.Store(session)
	defer sm.Delete(key)
	h := NewHandler(nil, sm)

	err := h.HandleRealtime(httptest.NewRecorder(), requestWithSessionID(key.String()))
	require.Error(t, err)
	assert.Equal(t, SessionIdle, session.State())

	require.True(t, session.Acquire())
	err = h.HandleRealtime(httptest.NewRecorder(), requestWithSessionID(key.String()))
	require.Error(t, err)
	assert.Equal(t, SessionPending, session.State())
}

func TestForwardMachineJSONErrorPropagation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte(`{"code":200,"message":"ok","data":{"hello":"world"}}`))
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":404,"message":"workflow not found"}`))
		default:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("upstream down"))
		}
	}))
	defer server.Close()
	machine := machineForServer(t, server.URL)

	data, err := machine.forwardJSON[map[string]string](context.Background(), http.MethodGet, "/ok", nil)
	require.NoError(t, err)
	assert.Equal(t, "world", data["hello"])

	_, err = machine.forwardJSON[any](context.Background(), http.MethodGet, "/missing", nil)
	srvErr, ok := errors.AsType[*errcode.ServerError](err)
	require.True(t, ok)
	assert.Equal(t, http.StatusNotFound, srvErr.Status)
	assert.Equal(t, http.StatusNotFound, srvErr.Code)
	assert.Equal(t, "workflow not found", srvErr.Message)

	_, err = machine.forwardJSON[any](context.Background(), http.MethodGet, "/other", nil)
	srvErr, ok = errors.AsType[*errcode.ServerError](err)
	require.True(t, ok)
	assert.Equal(t, http.StatusBadGateway, srvErr.Status)
	assert.Equal(t, "upstream down", srvErr.Message)
}

func TestHandlerSessionLifecycleForwarding(t *testing.T) {
	key := testSessionKey(1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/sessions":
			_, _ = w.Write([]byte(`{"code":200,"message":"ok","data":{"session_id":"` + key.String() + `"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/sessions/health/"+key.String():
			_, _ = w.Write([]byte(`{"code":200,"message":"ok","data":{"state":"running"}}`))
		default:
			_, _ = w.Write([]byte(`{"code":200,"message":"ok"}`))
		}
	}))
	defer server.Close()
	p := newTestConnectionPool(4, 0)
	defer p.Shutdown()
	machine := machineForServer(t, server.URL)
	machine.Pool = p
	machine.state.Store(int32(MachineStateActive))
	sm := newTestSessionManager()
	manager := &MachineManager{items: map[string]*Machine{machine.ID: machine}}
	h := NewHandler(manager, sm)

	sid, err := h.CreateSession(context.Background(), map[string]string{"name": "demo"})
	require.NoError(t, err)
	assert.Equal(t, key.String(), sid)
	session, exists := sm.Load(key)
	require.True(t, exists)
	require.Same(t, machine, session.machine)
	assert.Equal(t, int32(1), machine.Sessions())

	health, err := h.SessionHealth[map[string]string](context.Background(), key.String())
	require.NoError(t, err)
	assert.Equal(t, "running", health["state"])

	session.lastActiveAt.Store(time.Now().Add(-time.Second).UnixMilli())
	require.NoError(t, h.RenewSession(context.Background(), key.String()))
	assert.Greater(t, session.lastActiveAt.Load(), time.Now().Add(-time.Second).UnixMilli())

	require.NoError(t, h.DeleteSession(context.Background(), key.String()))
	_, exists = sm.Load(key)
	assert.False(t, exists)
	assert.Zero(t, machine.Sessions())
}

func TestHandlerSessionCreateCleansUpWhenPoolIsFull(t *testing.T) {
	key := testSessionKey(2)
	var deleted atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/sessions":
			_, _ = w.Write([]byte(`{"code":200,"message":"ok","data":{"session_id":"` + key.String() + `"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/sessions/"+key.String():
			deleted.Store(true)
			_, _ = w.Write([]byte(`{"code":200,"message":"ok"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	p := newTestConnectionPool(1, 1)
	defer p.Shutdown()
	_, ok := p.TryBind(testSessionKey(1))
	require.True(t, ok)

	machine := machineForServer(t, server.URL)
	machine.Pool = p
	machine.state.Store(int32(MachineStateActive))
	sm := newTestSessionManager()
	h := NewHandler(&MachineManager{items: map[string]*Machine{machine.ID: machine}}, sm)

	_, err := h.CreateSession(context.Background(), map[string]string{"name": "demo"})
	serverErr, ok := errors.AsType[*errcode.ServerError](err)
	require.True(t, ok)
	assert.Equal(t, http.StatusServiceUnavailable, serverErr.Status)
	assert.True(t, deleted.Load())
	_, exists := sm.Load(key)
	assert.False(t, exists)
	assert.Zero(t, machine.Sessions())
}

func requestWithSessionID(id string) *http.Request {
	request := httptest.NewRequest(http.MethodGet, "/sessions/"+id, nil)
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add("id", id)
	return request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
}

func machineForServer(t *testing.T, serverURL string) *Machine {
	t.Helper()
	u, err := url.Parse(serverURL)
	require.NoError(t, err)
	host, port, err := net.SplitHostPort(u.Host)
	require.NoError(t, err)
	value, err := strconv.Atoi(port)
	require.NoError(t, err)
	return &Machine{ID: "machine", Host: host, Port: value, sessions: make(map[protocol.SessionKey]struct{})}
}
