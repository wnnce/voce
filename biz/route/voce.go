package route

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	pb "github.com/wnnce/voce/api/voce/v1"
	"github.com/wnnce/voce/biz/handler"
	"github.com/wnnce/voce/biz/realtime"
	"github.com/wnnce/voce/pkg/httpx"
)

type AppContainer struct {
	Workflow *handler.WorkflowHandler
	Session  *handler.SessionHandler
	Plugin   *handler.PluginHandler
	Metrics  http.Handler
	Machine  *handler.MachineHandler
	Realtime *realtime.Handler
	Agora    func(api huma.API)
	WebRTC   func(api huma.API)
	Grpc     pb.VoceServiceServer
}

func RegisterVoceRouter(router chi.Router, container AppContainer) {
	api := httpx.NewOpenAPI(
		router,
		"Voce API",
		"1.0.0",
		"Low-latency Go DAG runtime API for real-time voice AI pipelines.",
	)

	handler.RegisterHealthRoute(api)

	if container.Workflow != nil {
		container.Workflow.RegisterRoutes(api)
	}
	if container.Plugin != nil {
		container.Plugin.RegisterRoutes(api)
	}
	if container.Session != nil {
		container.Session.RegisterRoutes(api)
	}

	// Agora attach is standalone-only: the gateway never builds this handler.
	if container.Agora != nil {
		container.Agora(api)
	}
	if container.WebRTC != nil {
		container.WebRTC(api)
	}

	if container.Metrics != nil {
		router.Handle("/metrics", container.Metrics)
	}
	if container.Realtime != nil {
		router.Get("/realtime/{id}", httpx.Wrap(container.Realtime.Connect))
	}
	if container.Machine != nil {
		router.Get("/pool", httpx.Wrap(container.Machine.PoolConnection))
	}

	router.Handle("/*", http.HandlerFunc(httpx.WebHandler))
}
