package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wnnce/voce/internal/errcode"
)

func TestNewOpenAPIAndNativeServerErrorEnvelope(t *testing.T) {
	type echoInput struct {
		Body struct {
			Name string `json:"name" minLength:"1"`
		}
	}

	r := chi.NewRouter()
	api := NewOpenAPI(r, "Test API", "1.0.0", "Test description")
	huma.Register(api, huma.Operation{
		OperationID: "echo",
		Method:      http.MethodPost,
		Path:        "/echo",
	}, func(_ context.Context, in *echoInput) (*Response[string], error) {
		switch in.Body.Name {
		case "missing":
			return nil, errcode.NewNotFound("item not found")
		case "boom":
			return nil, errors.New("plain internal failure")
		default:
			return OK(in.Body.Name), nil
		}
	})

	t.Run("serves OpenAPI 3.1 json, yaml, and Scalar docs", func(t *testing.T) {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
		require.Equal(t, http.StatusOK, rec.Code)

		var spec map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &spec))
		assert.Equal(t, "3.1.0", spec["openapi"])
		paths, ok := spec["paths"].(map[string]any)
		require.True(t, ok)
		assert.Contains(t, paths, "/echo")

		recYAML := httptest.NewRecorder()
		r.ServeHTTP(recYAML, httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil))
		require.Equal(t, http.StatusOK, recYAML.Code)
		assert.Contains(t, recYAML.Body.String(), "openapi: 3.1.0")

		recDocs := httptest.NewRecorder()
		r.ServeHTTP(recDocs, httptest.NewRequest(http.MethodGet, "/docs", nil))
		require.Equal(t, http.StatusOK, recDocs.Code)
		assert.Contains(t, recDocs.Body.String(), "scalar")
	})

	t.Run("validation errors use errcode.ServerError JSON envelope", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
		assert.Contains(t, rec.Header().Get("Content-Type"), "application/json")

		var errBody errcode.ServerError
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &errBody))
		assert.Equal(t, http.StatusUnprocessableEntity, errBody.Code)
		assert.NotEmpty(t, errBody.Message)
		assert.NotZero(t, errBody.Timestamp)
		assert.NotEmpty(t, errBody.Errors)
	})

	t.Run("domain ServerError and plain error render directly without adapters", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader(`{"name":"missing"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusNotFound, rec.Code)
		var notFound errcode.ServerError
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &notFound))
		assert.Equal(t, http.StatusNotFound, notFound.Code)
		assert.Equal(t, "item not found", notFound.Message)

		req2 := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader(`{"name":"boom"}`))
		req2.Header.Set("Content-Type", "application/json")
		rec2 := httptest.NewRecorder()
		r.ServeHTTP(rec2, req2)

		assert.Equal(t, http.StatusInternalServerError, rec2.Code)
		var internal errcode.ServerError
		require.NoError(t, json.Unmarshal(rec2.Body.Bytes(), &internal))
		assert.Equal(t, http.StatusInternalServerError, internal.Code)
		assert.Equal(t, "plain internal failure", internal.Message)
	})
}
