package gateway_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	bizgw "github.com/wnnce/voce/biz/gateway"
	"github.com/wnnce/voce/config"
	gw "github.com/wnnce/voce/internal/gateway"
	"github.com/wnnce/voce/pkg/result"
)

func TestRegisterRouter_OpenAPIAndGatewayEndpoints(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sm := gw.NewSessionManager(ctx, time.Minute, time.Minute)
	mm := gw.NewMachineManager(ctx, config.GatewayServerConfig{
		HeartbeatInterval: time.Minute,
		CleanupInterval:   time.Minute,
		SuspendTimeout:    time.Minute,
	}, sm, nil)
	h := gw.NewHandler(mm, sm)

	router := bizgw.RegisterRouter(h, nil)

	t.Run("OpenAPI spec includes gateway and proxied endpoints", func(t *testing.T) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
		require.Equal(t, http.StatusOK, rec.Code)

		var spec struct {
			OpenAPI string                    `json:"openapi"`
			Info    struct{ Title string }    `json:"info"`
			Paths   map[string]map[string]any `json:"paths"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &spec))
		assert.Equal(t, "3.1.0", spec.OpenAPI)
		assert.Equal(t, "Voce Gateway API", spec.Info.Title)

		for _, p := range []string{
			"/health",
			"/state",
			"/plugins",
			"/workflows",
			"/workflows/{id}",
			"/sessions",
			"/sessions/health/{id}",
			"/sessions/renew/{id}",
			"/sessions/{id}",
		} {
			assert.Contains(t, spec.Paths, p, "expected path %s in Gateway OpenAPI spec", p)
		}

		docsRec := httptest.NewRecorder()
		router.ServeHTTP(docsRec, httptest.NewRequest(http.MethodGet, "/docs", nil))
		assert.Equal(t, http.StatusOK, docsRec.Code)
	})

	t.Run("native health and state endpoints work while proxied routes stay proxied", func(t *testing.T) {
		healthRec := httptest.NewRecorder()
		router.ServeHTTP(healthRec, httptest.NewRequest(http.MethodGet, "/health", nil))
		require.Equal(t, http.StatusOK, healthRec.Code)

		stateRec := httptest.NewRecorder()
		router.ServeHTTP(stateRec, httptest.NewRequest(http.MethodGet, "/state", nil))
		require.Equal(t, http.StatusOK, stateRec.Code)
		var stateRes result.Result[gw.StateResponse]
		require.NoError(t, json.Unmarshal(stateRec.Body.Bytes(), &stateRes))
		assert.Equal(t, http.StatusOK, stateRes.Code)
		assert.Equal(t, 0, stateRes.Data.Machines)

		// Native Huma validation runs at gateway edge before hitting backend machines.
		invalidSessionReq := httptest.NewRequest(http.MethodPost, "/sessions", bytes.NewBufferString(`{}`))
		invalidSessionReq.Header.Set("Content-Type", "application/json")
		invalidSessionRec := httptest.NewRecorder()
		router.ServeHTTP(invalidSessionRec, invalidSessionReq)
		assert.Equal(t, http.StatusUnprocessableEntity, invalidSessionRec.Code)

		// Control-plane forwarding returns 503 when no machines are active.
		proxyRec := httptest.NewRecorder()
		router.ServeHTTP(proxyRec, httptest.NewRequest(http.MethodGet, "/plugins", nil))
		assert.Equal(t, http.StatusServiceUnavailable, proxyRec.Code)
	})
}
