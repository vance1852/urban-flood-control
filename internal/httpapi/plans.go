package httpapi

import (
	"net/http"

	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/service"
)

func (api *API) createPlan(writer http.ResponseWriter, request *http.Request) {
	var body service.CreatePlanInput
	if err := decodeJSON(writer, request, &body); err != nil {
		writeError(writer, request, err)
		return
	}
	view, err := api.service.CreatePlan(request.Context(), body)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusCreated, map[string]any{"data": view})
}

func (api *API) getPlan(writer http.ResponseWriter, request *http.Request) {
	id, err := pathInt64(request, "plan_id")
	if err != nil {
		writeError(writer, request, err)
		return
	}
	view, err := api.service.Plan(request.Context(), id)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"data": view})
}

func (api *API) activatePlan(writer http.ResponseWriter, request *http.Request) {
	id, err := pathInt64(request, "plan_id")
	if err != nil {
		writeError(writer, request, err)
		return
	}
	var body versionRequest
	if err := decodeJSON(writer, request, &body); err != nil {
		writeError(writer, request, err)
		return
	}
	view, err := api.service.ActivatePlan(request.Context(), id, body.Version)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"data": view})
}

type transitionStepRequest struct {
	Version int64             `json:"version"`
	Status  domain.StepStatus `json:"status"`
}

func (api *API) transitionStep(writer http.ResponseWriter, request *http.Request) {
	planID, err := pathInt64(request, "plan_id")
	if err != nil {
		writeError(writer, request, err)
		return
	}
	stepID, err := pathInt64(request, "step_id")
	if err != nil {
		writeError(writer, request, err)
		return
	}
	var body transitionStepRequest
	if err := decodeJSON(writer, request, &body); err != nil {
		writeError(writer, request, err)
		return
	}
	view, err := api.service.AdvancePlanStep(request.Context(), planID, stepID, body.Version, body.Status)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"data": view})
}
