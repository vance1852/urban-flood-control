package httpapi

import (
	"net/http"

	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (api *API) listCatchments(writer http.ResponseWriter, request *http.Request) {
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
	items, total, err := api.service.Catchments(request.Context(), domain.Page{Limit: limit, Offset: offset})
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"data": items, "page": map[string]any{"limit": limit, "offset": offset, "total": total}})
}

func (api *API) createCatchment(writer http.ResponseWriter, request *http.Request) {
	var body domain.Catchment
	if err := decodeJSON(writer, request, &body); err != nil {
		writeError(writer, request, err)
		return
	}
	item, err := api.service.CreateCatchment(request.Context(), body)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusCreated, map[string]any{"data": item})
}

func (api *API) createConduit(writer http.ResponseWriter, request *http.Request) {
	var body domain.Conduit
	if err := decodeJSON(writer, request, &body); err != nil {
		writeError(writer, request, err)
		return
	}
	item, err := api.service.CreateConduit(request.Context(), body)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusCreated, map[string]any{"data": item})
}

func (api *API) createSensor(writer http.ResponseWriter, request *http.Request) {
	var body domain.Sensor
	if err := decodeJSON(writer, request, &body); err != nil {
		writeError(writer, request, err)
		return
	}
	item, err := api.service.CreateSensor(request.Context(), body)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusCreated, map[string]any{"data": item})
}
