package route_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/invopop/jsonschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wnnce/voce/biz/handler"
	"github.com/wnnce/voce/biz/route"
	"github.com/wnnce/voce/internal/engine"
	"github.com/wnnce/voce/internal/errcode"
	"github.com/wnnce/voce/internal/protocol"
	agora "github.com/wnnce/voce/internal/rtc/agora"
	"github.com/wnnce/voce/internal/rtc/webrtc"
	"github.com/wnnce/voce/internal/rtc/webrtc/media"
	"github.com/wnnce/voce/pkg/result"
)

const testRoutePluginName = "route_openapi_test_plugin"

type testRoutePluginConfig struct {
	Greeting string `json:"greeting" jsonschema:"description=Greeting prefix"`
}

func (c *testRoutePluginConfig) Decode(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, c)
}

func (*testRoutePluginConfig) Schema() *jsonschema.Schema {
	return jsonschema.Reflect(&testRoutePluginConfig{})
}

func init() {
	_ = engine.RegisterPlugin(func(_ *testRoutePluginConfig) engine.Plugin {
		return &engine.BuiltinPlugin{}
	}, engine.PluginMetadata{
		Name:        testRoutePluginName,
		Description: "Test plugin for OpenAPI route verification",
	})
}

type stubWebRTCProvider struct {
	name  string
	label string
}

func (s *stubWebRTCProvider) Name() string { return s.name }
func (s *stubWebRTCProvider) Metadata() webrtc.Metadata {
	return webrtc.Metadata{Label: s.label, Description: "Stub provider"}
}
func (s *stubWebRTCProvider) Negotiate(_ context.Context, _ webrtc.NegotiateRequest) (*webrtc.NegotiateResult, error) {
	return &webrtc.NegotiateResult{Credentials: map[string]string{"provider": s.name}}, nil
}
func (s *stubWebRTCProvider) ICEServers(_ context.Context, _ protocol.SessionKey) ([]media.ICEConfig, error) {
	return nil, nil
}
func (s *stubWebRTCProvider) Teardown(_ context.Context, _ string) error { return nil }

func newTestVoceRouter(t *testing.T) (chi.Router, func()) {
	t.Helper()

	store := engine.NewPluginStore(engine.LocalPluginResource())
	wm := engine.NewFileWorkflowConfigManager(t.TempDir(), store)
	sm := engine.NewSessionManager(wm, store, time.Minute)

	reg := webrtc.NewRegistry()
	require.NoError(t, reg.Register(&stubWebRTCProvider{name: "wtn", label: "Volcengine WTN"}))
	rtcSvc, err := webrtc.NewService(reg, sm)
	require.NoError(t, err)

	r := chi.NewRouter()
	route.RegisterVoceRouter(r, route.AppContainer{
		Workflow: handler.NewWorkflowHandler(wm),
		Plugin:   handler.NewPluginHandler(store),
		Session:  handler.NewStandaloneSessionHandler(sm),
		WebRTC:   webrtc.NewHandler(sm, rtcSvc).RegisterRoutes,
		Agora:    agora.NewHandler(sm, nil).RegisterRoutes,
	})

	cleanup := func() {
		rtcSvc.Close()
		sm.Stop()
	}
	return r, cleanup
}

func TestRegisterVoceRouter_OpenAPISpecAndDocs(t *testing.T) {
	r, cleanup := newTestVoceRouter(t)
	defer cleanup()

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	require.Equal(t, http.StatusOK, rec.Code)

	var spec struct {
		OpenAPI string                    `json:"openapi"`
		Info    struct{ Title string }    `json:"info"`
		Paths   map[string]map[string]any `json:"paths"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &spec))
	assert.Equal(t, "3.1.0", spec.OpenAPI)
	assert.Equal(t, "Voce API", spec.Info.Title)

	expectedPaths := []string{
		"/health",
		"/plugins",
		"/workflows",
		"/workflows/{id}",
		"/sessions",
		"/sessions/health/{id}",
		"/sessions/renew/{id}",
		"/sessions/{id}",
		"/webrtc/providers",
		"/webrtc/{id}",
		"/webrtc/{id}/{provider}",
		"/agora/{id}",
	}
	for _, p := range expectedPaths {
		assert.Contains(t, spec.Paths, p, "expected path %s in OpenAPI spec", p)
	}

	yamlRec := httptest.NewRecorder()
	r.ServeHTTP(yamlRec, httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil))
	assert.Equal(t, http.StatusOK, yamlRec.Code)
	assert.Contains(t, yamlRec.Body.String(), "openapi: 3.1.0")

	docsRec := httptest.NewRecorder()
	r.ServeHTTP(docsRec, httptest.NewRequest(http.MethodGet, "/docs", nil))
	assert.Equal(t, http.StatusOK, docsRec.Code)
	assert.Contains(t, docsRec.Body.String(), "/openapi.json")
}

func TestRegisterVoceRouter_Endpoints(t *testing.T) {
	r, cleanup := newTestVoceRouter(t)
	defer cleanup()

	t.Run("health and plugins", func(t *testing.T) {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
		require.Equal(t, http.StatusOK, rec.Code)

		var healthRes result.Result[any]
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &healthRes))
		assert.Equal(t, http.StatusOK, healthRes.Code)
		assert.Equal(t, "ok", healthRes.Message)

		plugRec := httptest.NewRecorder()
		r.ServeHTTP(plugRec, httptest.NewRequest(http.MethodGet, "/plugins", nil))
		require.Equal(t, http.StatusOK, plugRec.Code)

		var plugRes struct {
			Code int `json:"code"`
			Data []struct {
				Name   string         `json:"name"`
				Schema map[string]any `json:"schema"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(plugRec.Body.Bytes(), &plugRes))
		assert.Equal(t, http.StatusOK, plugRes.Code)

		found := false
		for _, p := range plugRes.Data {
			if p.Name == testRoutePluginName {
				found = true
				assert.NotEmpty(t, p.Schema, "plugin JSON schema must serialize as object")
			}
		}
		assert.True(t, found)
	})

	t.Run("workflow CRUD and session lifecycle", func(t *testing.T) {
		// Partial workflow payload omitting optional id/scheduler_mode/metadata/config
		wfBody := `{"name":"demo_wf","head":"n1","nodes":[{"id":"n1","plugin":"` + testRoutePluginName + `"}]}`
		req := httptest.NewRequest(http.MethodPost, "/workflows", bytes.NewBufferString(wfBody))
		req.Header.Set("Content-Type", "application/json")
		saveRec := httptest.NewRecorder()
		r.ServeHTTP(saveRec, req)
		require.Equal(t, http.StatusOK, saveRec.Code, saveRec.Body.String())

		// Create session
		sessReq := httptest.NewRequest(http.MethodPost, "/sessions", bytes.NewBufferString(`{"name":"demo_wf"}`))
		sessReq.Header.Set("Content-Type", "application/json")
		sessRec := httptest.NewRecorder()
		r.ServeHTTP(sessRec, sessReq)
		require.Equal(t, http.StatusOK, sessRec.Code, sessRec.Body.String())

		var createRes result.Result[handler.CreateSessionResponse]
		require.NoError(t, json.Unmarshal(sessRec.Body.Bytes(), &createRes))
		sessionID := createRes.Data.SessionID
		require.NotEmpty(t, sessionID)

		// Session health
		healthRec := httptest.NewRecorder()
		r.ServeHTTP(healthRec, httptest.NewRequest(http.MethodGet, "/sessions/health/"+sessionID, nil))
		require.Equal(t, http.StatusOK, healthRec.Code)
		var healthRes result.Result[handler.HealthResponse]
		require.NoError(t, json.Unmarshal(healthRec.Body.Bytes(), &healthRes))
		assert.Equal(t, "running", healthRes.Data.State)

		// Renew session
		renewRec := httptest.NewRecorder()
		r.ServeHTTP(renewRec, httptest.NewRequest(http.MethodPost, "/sessions/renew/"+sessionID, nil))
		require.Equal(t, http.StatusOK, renewRec.Code)

		// Delete session
		delRec := httptest.NewRecorder()
		r.ServeHTTP(delRec, httptest.NewRequest(http.MethodDelete, "/sessions/"+sessionID, nil))
		require.Equal(t, http.StatusOK, delRec.Code)

		// Deleted session now returns 404 in Voce error envelope
		notFoundRec := httptest.NewRecorder()
		r.ServeHTTP(notFoundRec, httptest.NewRequest(http.MethodGet, "/sessions/health/"+sessionID, nil))
		assert.Equal(t, http.StatusNotFound, notFoundRec.Code)
		var apiErr errcode.ServerError
		require.NoError(t, json.Unmarshal(notFoundRec.Body.Bytes(), &apiErr))
		assert.Equal(t, http.StatusNotFound, apiErr.Code)
		assert.Equal(t, "Session not found", apiErr.Message)
	})

	t.Run("webrtc providers and optional body attach", func(t *testing.T) {
		provRec := httptest.NewRecorder()
		r.ServeHTTP(provRec, httptest.NewRequest(http.MethodGet, "/webrtc/providers", nil))
		require.Equal(t, http.StatusOK, provRec.Code)
		var provRes result.Result[webrtc.ProvidersResponse]
		require.NoError(t, json.Unmarshal(provRec.Body.Bytes(), &provRes))
		assert.Equal(t, "wtn", provRes.Data.Default)
		require.Len(t, provRes.Data.Providers, 1)

		// Empty body without Content-Type must be accepted by Huma and reach handler validation (404 for unknown UUID).
		unknownID := uuid.New().String()
		emptyRec := httptest.NewRecorder()
		r.ServeHTTP(emptyRec, httptest.NewRequest(http.MethodPost, "/webrtc/"+unknownID, nil))
		assert.Equal(t, http.StatusNotFound, emptyRec.Code)

		// Path provider route also works.
		pathRec := httptest.NewRecorder()
		r.ServeHTTP(pathRec, httptest.NewRequest(http.MethodPost, "/webrtc/"+unknownID+"/wtn", nil))
		assert.Equal(t, http.StatusNotFound, pathRec.Code)

		// Optional JSON body route also works.
		bodyReq := httptest.NewRequest(http.MethodPost, "/webrtc/"+unknownID, bytes.NewBufferString(`{"provider":"wtn"}`))
		bodyReq.Header.Set("Content-Type", "application/json")
		bodyRec := httptest.NewRecorder()
		r.ServeHTTP(bodyRec, bodyReq)
		assert.Equal(t, http.StatusNotFound, bodyRec.Code)
	})
}
