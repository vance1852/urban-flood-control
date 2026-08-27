package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/vance1852/urban-flood-control/internal/auth"
	"github.com/vance1852/urban-flood-control/internal/middleware"
	"github.com/vance1852/urban-flood-control/internal/service"
	"github.com/vance1852/urban-flood-control/internal/storage"
)

type API struct {
	service *service.Service
	auth    *auth.Service
	store   *storage.Store
	logger  *slog.Logger
}

func New(service *service.Service, authService *auth.Service, store *storage.Store, logger *slog.Logger) http.Handler {
	api := &API{service: service, auth: authService, store: store, logger: logger}
	public := http.NewServeMux()
	public.HandleFunc("GET /healthz", api.health)
	public.HandleFunc("GET /readyz", api.ready)
	public.HandleFunc("POST /api/v1/login", api.login)

	protected := http.NewServeMux()
	protected.HandleFunc("POST /api/v1/logout", api.logout)
	protected.HandleFunc("POST /api/v1/users", api.createUser)
	protected.HandleFunc("GET /api/v1/catchments", api.listCatchments)
	protected.HandleFunc("POST /api/v1/catchments", api.createCatchment)
	protected.HandleFunc("POST /api/v1/conduits", api.createConduit)
	protected.HandleFunc("POST /api/v1/sensors", api.createSensor)
	protected.HandleFunc("POST /api/v1/readings", api.ingestReading)
	protected.HandleFunc("POST /api/v1/readings/batch", api.ingestReadingBatch)
	protected.HandleFunc("GET /api/v1/incidents", api.listIncidents)
	protected.HandleFunc("GET /api/v1/incidents/{incident_id}", api.getIncident)
	protected.HandleFunc("POST /api/v1/incidents/{incident_id}/acknowledge", api.acknowledgeIncident)
	protected.HandleFunc("POST /api/v1/incidents/{incident_id}/resolve", api.resolveIncident)
	protected.HandleFunc("POST /api/v1/incidents/{incident_id}/close", api.closeIncident)
	protected.HandleFunc("POST /api/v1/plans", api.createPlan)
	protected.HandleFunc("GET /api/v1/plans/{plan_id}", api.getPlan)
	protected.HandleFunc("POST /api/v1/plans/{plan_id}/activate", api.activatePlan)
	protected.HandleFunc("POST /api/v1/plans/{plan_id}/steps/{step_id}/transition", api.transitionStep)
	protected.HandleFunc("POST /api/v1/pump-commands", api.requestPumpCommand)
	protected.HandleFunc("POST /api/v1/pump-commands/{command_id}/approve", api.approvePumpCommand)
	protected.HandleFunc("GET /api/v1/incidents/{incident_id}/pump-commands", api.listPumpCommands)
	protected.HandleFunc("GET /api/v1/audit-events", api.listAuditEvents)

	root := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/healthz" || request.URL.Path == "/readyz" || request.URL.Path == "/api/v1/login" {
			public.ServeHTTP(writer, request)
			return
		}
		middleware.Authenticate(authService, protected).ServeHTTP(writer, request)
	})
	return middleware.RequestID(middleware.AccessLog(logger, middleware.Recovery(logger, root)))
}
