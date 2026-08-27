package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (api *API) listIncidents(writer http.ResponseWriter, request *http.Request) {
	limit, err := queryInt(request, "limit", 50)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	offset, err := queryInt(request, "offset", 0)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	catchmentID, err := queryInt(request, "catchment_id", 0)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	filter := domain.IncidentFilter{
		Page: domain.Page{Limit: limit, Offset: offset}, CatchmentID: int64(catchmentID), Sort: request.URL.Query().Get("sort"),
		Statuses: parseStatuses(request.URL.Query().Get("status")), Severities: parseSeverities(request.URL.Query().Get("severity")),
	}
	items, total, err := api.service.Incidents(request.Context(), filter)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"data": items, "page": map[string]any{"limit": limit, "offset": offset, "total": total}})
}

func parseStatuses(value string) []domain.IncidentStatus {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]domain.IncidentStatus, 0, len(parts))
	for _, part := range parts {
		result = append(result, domain.IncidentStatus(strings.TrimSpace(part)))
	}
	return result
}

func parseSeverities(value string) []domain.Severity {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]domain.Severity, 0, len(parts))
	for _, part := range parts {
		result = append(result, domain.Severity(strings.TrimSpace(part)))
	}
	return result
}

func (api *API) getIncident(writer http.ResponseWriter, request *http.Request) {
	id, err := pathInt64(request, "incident_id")
	if err != nil {
		writeError(writer, request, err)
		return
	}
	item, err := api.service.Incident(request.Context(), id)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"data": item})
}

type versionRequest struct {
	Version int64 `json:"version"`
}

func (api *API) acknowledgeIncident(writer http.ResponseWriter, request *http.Request) {
	api.transitionIncident(writer, request, api.service.AcknowledgeIncident)
}

func (api *API) resolveIncident(writer http.ResponseWriter, request *http.Request) {
	api.transitionIncident(writer, request, api.service.ResolveIncident)
}

func (api *API) closeIncident(writer http.ResponseWriter, request *http.Request) {
	api.transitionIncident(writer, request, api.service.CloseIncident)
}

func (api *API) transitionIncident(writer http.ResponseWriter, request *http.Request, transition func(context.Context, int64, int64) (domain.Incident, error)) {
	id, err := pathInt64(request, "incident_id")
	if err != nil {
		writeError(writer, request, err)
		return
	}
	var body versionRequest
	if err := decodeJSON(writer, request, &body); err != nil {
		writeError(writer, request, err)
		return
	}
	item, err := transition(request.Context(), id, body.Version)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"data": item})
}
