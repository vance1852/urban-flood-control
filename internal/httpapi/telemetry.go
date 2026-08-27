package httpapi

import (
	"net/http"
	"strconv"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/service"
)

func (api *API) ingestReading(writer http.ResponseWriter, request *http.Request) {
	var body service.IngestReadingInput
	if err := decodeJSON(writer, request, &body); err != nil {
		writeError(writer, request, err)
		return
	}
	body.IdempotencyKey = request.Header.Get("Idempotency-Key")
	result, err := api.service.IngestReading(request.Context(), body)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	status := http.StatusCreated
	if result.Replayed {
		status = http.StatusOK
	}
	writeJSON(writer, status, map[string]any{"data": result})
}

type readingBatchRequest struct {
	Items []service.IngestReadingInput `json:"items"`
}

func (api *API) ingestReadingBatch(writer http.ResponseWriter, request *http.Request) {
	var body readingBatchRequest
	if err := decodeJSON(writer, request, &body); err != nil {
		writeError(writer, request, err)
		return
	}
	prefix := request.Header.Get("Idempotency-Key")
	if prefix == "" {
		writeError(writer, request, apperror.New(apperror.KindValidation, "idempotency_key_required", "Idempotency-Key header is required"))
		return
	}
	for index := range body.Items {
		body.Items[index].IdempotencyKey = batchItemKey(prefix, index)
	}
	results, err := api.service.IngestReadingBatch(request.Context(), body.Items)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusMultiStatus, map[string]any{"data": results})
}

func batchItemKey(prefix string, index int) string {
	slot := index % 2
	return prefix + ":" + strconv.Itoa(slot)
}
