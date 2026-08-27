package httpapi

import (
	"net/http"

	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/service"
)

func (api *API) requestPumpCommand(writer http.ResponseWriter, request *http.Request) {
	var body service.RequestPumpInput
	if err := decodeJSON(writer, request, &body); err != nil {
		writeError(writer, request, err)
		return
	}
	command, err := api.service.RequestPumpCommand(request.Context(), body)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusCreated, map[string]any{"data": command})
}

func (api *API) approvePumpCommand(writer http.ResponseWriter, request *http.Request) {
	id, err := pathInt64(request, "command_id")
	if err != nil {
		writeError(writer, request, err)
		return
	}
	var body versionRequest
	if err := decodeJSON(writer, request, &body); err != nil {
		writeError(writer, request, err)
		return
	}
	command, err := api.service.ApprovePumpCommand(request.Context(), id, body.Version)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"data": command})
}

func (api *API) listPumpCommands(writer http.ResponseWriter, request *http.Request) {
	incidentID, err := pathInt64(request, "incident_id")
	if err != nil {
		writeError(writer, request, err)
		return
	}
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
	items, total, err := api.service.PumpCommands(request.Context(), incidentID, domain.Page{Limit: limit, Offset: offset})
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"data": items, "page": map[string]any{"limit": limit, "offset": offset, "total": total}})
}
