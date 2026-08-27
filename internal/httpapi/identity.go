package httpapi

import (
	"net/http"

	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/middleware"
)

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (api *API) login(writer http.ResponseWriter, request *http.Request) {
	var body loginRequest
	if err := decodeJSON(writer, request, &body); err != nil {
		writeError(writer, request, err)
		return
	}
	result, err := api.auth.Login(request.Context(), body.Username, body.Password)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"data": result})
}

func (api *API) logout(writer http.ResponseWriter, request *http.Request) {
	if err := api.auth.Logout(request.Context(), middleware.BearerToken(request)); err != nil {
		writeError(writer, request, err)
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}

type createUserRequest struct {
	Username    string      `json:"username"`
	DisplayName string      `json:"display_name"`
	Password    string      `json:"password"`
	Role        domain.Role `json:"role"`
}

func (api *API) createUser(writer http.ResponseWriter, request *http.Request) {
	var body createUserRequest
	if err := decodeJSON(writer, request, &body); err != nil {
		writeError(writer, request, err)
		return
	}
	user, err := api.service.CreateUser(request.Context(), body.Username, body.DisplayName, body.Password, body.Role)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusCreated, map[string]any{"data": user})
}
