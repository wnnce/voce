package handler

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/invopop/jsonschema"
	"github.com/wnnce/voce/internal/engine"
	"github.com/wnnce/voce/pkg/httpx"
)

type PluginHandler struct {
	store *engine.PluginStore
}

func NewPluginHandler(store *engine.PluginStore) *PluginHandler {
	return &PluginHandler{store: store}
}

// PluginSchema wraps an invopop JSON Schema so it serializes identically while
// exposing a clean generic object schema to OpenAPI 3.1.
type PluginSchema struct {
	raw *jsonschema.Schema
}

func (s PluginSchema) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.raw)
}

func (s *PluginSchema) UnmarshalJSON(data []byte) error {
	var raw jsonschema.Schema
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	s.raw = &raw
	return nil
}

func (PluginSchema) Schema(_ huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type:                 huma.TypeObject,
		Description:          "JSON Schema describing the plugin configuration object.",
		AdditionalProperties: true,
	}
}

type PluginInfo struct {
	Namespace   string                `json:"namespace" doc:"Plugin namespace (empty for local built-in plugins)."`
	Name        string                `json:"name" doc:"Plugin name."`
	Description string                `json:"description,omitzero" doc:"Human-readable plugin description."`
	Schema      *PluginSchema         `json:"schema,omitzero" doc:"JSON Schema for plugin configuration."`
	Inputs      []engine.Property     `json:"inputs,omitzero" doc:"Declared input property contracts."`
	Outputs     []engine.Property     `json:"outputs,omitzero" doc:"Declared output property contracts."`
	Ports       []engine.PortMetadata `json:"ports,omitzero" doc:"Declared output port metadata."`
}

func (h *PluginHandler) List(_ context.Context, _ *struct{}) (*httpx.Response[[]PluginInfo], error) {
	descriptors := h.store.ListPluginBuilders()
	list := make([]PluginInfo, 0, len(descriptors))

	for _, descriptor := range descriptors {
		b := descriptor.Builder
		var pluginSchema *PluginSchema
		if s := b.Schema(); s != nil {
			pluginSchema = &PluginSchema{raw: s}
		}
		list = append(list, PluginInfo{
			Namespace:   descriptor.Namespace,
			Name:        b.Name(),
			Description: b.Description(),
			Schema:      pluginSchema,
			Inputs:      b.Inputs(),
			Outputs:     b.Outputs(),
			Ports:       b.Ports(),
		})
	}
	return httpx.OK(list), nil
}

func (h *PluginHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-plugins",
		Method:      http.MethodGet,
		Path:        "/plugins",
		Summary:     "List registered plugins",
		Description: "Returns all registered local and remote plugins along with their configuration JSON Schema and port/property contracts.",
		Tags:        []string{"Plugins"},
	}, h.List)
}
