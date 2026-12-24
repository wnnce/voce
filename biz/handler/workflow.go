package handler

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"
	"github.com/wnnce/voce/internal/engine"
	"github.com/wnnce/voce/internal/errcode"
	"github.com/wnnce/voce/pkg/httpx"
)

type WorkflowHandler struct {
	wm engine.WorkflowConfigManager
}

func NewWorkflowHandler(wm engine.WorkflowConfigManager) *WorkflowHandler {
	return &WorkflowHandler{wm: wm}
}

type WorkflowIDInput struct {
	ID string `path:"id" doc:"Workflow identifier."`
}

type SaveWorkflowInput struct {
	Body engine.WorkflowConfig
}

func (h *WorkflowHandler) List(ctx context.Context, _ *struct{}) (*httpx.Response[[]engine.WorkflowConfig], error) {
	list, err := h.wm.List(ctx)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(list, func(a, b engine.WorkflowConfig) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return httpx.OK(list), nil
}

func (h *WorkflowHandler) Get(ctx context.Context, input *WorkflowIDInput) (*httpx.Response[engine.WorkflowConfig], error) {
	cfg, err := h.wm.Get(ctx, input.ID)
	if err != nil {
		if errors.Is(err, engine.ErrWorkflowNotFound) {
			return nil, errcode.NewNotFound(err.Error())
		}
		return nil, err
	}
	return httpx.OK(cfg), nil
}

func (h *WorkflowHandler) Save(ctx context.Context, input *SaveWorkflowInput) (*httpx.Response[engine.WorkflowConfig], error) {
	if err := h.wm.Save(ctx, input.Body); err != nil {
		if errors.Is(err, engine.ErrWorkflowNameExists) {
			return nil, errcode.NewConflict(err.Error())
		}
		return nil, err
	}
	return httpx.OK(input.Body), nil
}

func (h *WorkflowHandler) Delete(ctx context.Context, input *WorkflowIDInput) (*httpx.EmptyResponse, error) {
	if err := h.wm.Delete(ctx, input.ID); err != nil {
		return nil, err
	}
	return httpx.OKEmpty(), nil
}

//nolint:dupl // declarative OpenAPI route registrations naturally share structure
func (h *WorkflowHandler) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-workflows",
		Method:      http.MethodGet,
		Path:        "/workflows",
		Summary:     "List workflows",
		Description: "Returns all workflow configurations sorted by name and ID.",
		Tags:        []string{"Workflows"},
	}, h.List)

	huma.Register(api, huma.Operation{
		OperationID: "save-workflow",
		Method:      http.MethodPost,
		Path:        "/workflows",
		Summary:     "Create or update a workflow",
		Description: "Validates the workflow DAG against registered plugin contracts and persists the configuration.",
		Tags:        []string{"Workflows"},
	}, h.Save)

	huma.Register(api, huma.Operation{
		OperationID: "get-workflow",
		Method:      http.MethodGet,
		Path:        "/workflows/{id}",
		Summary:     "Get workflow by ID",
		Description: "Returns a single workflow configuration by its ID.",
		Tags:        []string{"Workflows"},
	}, h.Get)

	huma.Register(api, huma.Operation{
		OperationID: "delete-workflow",
		Method:      http.MethodDelete,
		Path:        "/workflows/{id}",
		Summary:     "Delete workflow",
		Description: "Deletes a persisted workflow configuration by its ID.",
		Tags:        []string{"Workflows"},
	}, h.Delete)
}
