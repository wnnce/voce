package webrtc

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wnnce/voce/internal/engine"
	"github.com/wnnce/voce/internal/errcode"
)

func TestHandler_Attach_Validation(t *testing.T) {
	sm := engine.NewSessionManager(nil, nil, time.Minute)
	defer sm.Stop()

	handler := NewHandler(sm, nil)

	t.Run("invalid session uuid returns bad request", func(t *testing.T) {
		_, err := handler.Attach(context.Background(), &AttachInput{ID: "not-a-uuid"})
		require.Error(t, err)
		var serverErr *errcode.ServerError
		require.ErrorAs(t, err, &serverErr)
		assert.Equal(t, http.StatusBadRequest, serverErr.Code)
	})

	t.Run("session not found returns 404", func(t *testing.T) {
		_, err := handler.Attach(context.Background(), &AttachInput{ID: uuid.New().String()})
		require.Error(t, err)
		var serverErr *errcode.ServerError
		require.ErrorAs(t, err, &serverErr)
		assert.Equal(t, http.StatusNotFound, serverErr.Code)
	})
}

func TestAttachError_Mappings(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		expectCode int
	}{
		{
			name:       "service closed",
			err:        ErrServiceClosed,
			expectCode: http.StatusServiceUnavailable,
		},
		{
			name:       "channel open or negotiation failed",
			err:        ErrNegotiationFailed,
			expectCode: http.StatusBadGateway,
		},
		{
			name:       "session busy",
			err:        ErrBusy,
			expectCode: http.StatusConflict,
		},
		{
			name:       "invalid session",
			err:        ErrInvalidSession,
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "context canceled",
			err:        context.Canceled,
			expectCode: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mapped := attachError(tt.err)
			var serverErr *errcode.ServerError
			require.ErrorAs(t, mapped, &serverErr)
			assert.Equal(t, tt.expectCode, serverErr.Code)
		})
	}
}

func TestHandler_Providers(t *testing.T) {
	sm := engine.NewSessionManager(nil, nil, time.Minute)
	defer sm.Stop()

	reg := NewRegistry()
	require.NoError(t, reg.Register(&mockProvider{name: "wtn", label: "Volcengine WTN"}))
	svc, err := NewService(reg, sm)
	require.NoError(t, err)
	defer svc.Close()

	handler := NewHandler(sm, svc)
	resp, err := handler.Providers(context.Background(), &struct{}{})
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Body)
	assert.Equal(t, http.StatusOK, resp.Body.Code)
	assert.Equal(t, "wtn", resp.Body.Data.Default)
	require.Len(t, resp.Body.Data.Providers, 1)
	assert.Equal(t, "wtn", resp.Body.Data.Providers[0].Name)
}
