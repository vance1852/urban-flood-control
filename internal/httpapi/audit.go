package httpapi

import (
	"net/http"

	"github.com/vance1852/urban-flood-control/internal/domain"
)

func (api *API) listAuditEvents(writer http.ResponseWriter, request *http.Request) {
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
	actorID, err := queryInt(request, "actor_id", 0)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	filter := domain.AuditFilter{
		Page: domain.Page{Limit: limit, Offset: offset}, ActorID: int64(actorID),
		ObjectType: request.URL.Query().Get("object_type"), ObjectID: request.URL.Query().Get("object_id"),
		Action: request.URL.Query().Get("action"),
	}
	items, total, err := api.service.AuditEvents(request.Context(), filter)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"data": items, "page": map[string]any{"limit": limit, "offset": offset, "total": total}})
}
