package httpapi

import (
	"context"
	"net/http"
	"time"
)

func (api *API) health(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]any{"status": "alive", "time": time.Now().UTC()})
}

func (api *API) ready(writer http.ResponseWriter, request *http.Request) {
	ctx, cancel := contextWithTimeout(request, 2*time.Second)
	defer cancel()
	if err := api.store.Ping(ctx); err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"status": "ready"})
}

func contextWithTimeout(request *http.Request, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(request.Context(), timeout)
}
