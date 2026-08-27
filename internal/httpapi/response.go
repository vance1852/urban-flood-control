package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/vance1852/urban-flood-control/internal/apperror"
	"github.com/vance1852/urban-flood-control/internal/requestctx"
)

type ErrorBody struct {
	Code      string            `json:"code"`
	Message   string            `json:"message"`
	RequestID string            `json:"request_id"`
	Fields    map[string]string `json:"fields,omitempty"`
}

type ErrorEnvelope struct {
	Error ErrorBody `json:"error"`
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}

func writeError(writer http.ResponseWriter, request *http.Request, err error) {
	status := statusFor(err)
	if status == http.StatusUnauthorized {
		writer.Header().Set("WWW-Authenticate", `Bearer realm="urban-flood-control"`)
	}
	writeJSON(writer, status, ErrorEnvelope{Error: ErrorBody{
		Code: apperror.CodeOf(err), Message: apperror.PublicMessage(err), RequestID: requestctx.RequestID(request.Context()),
		Fields: apperror.FieldsOf(err),
	}})
}

func statusFor(err error) int {
	switch apperror.KindOf(err) {
	case apperror.KindValidation:
		return http.StatusUnprocessableEntity
	case apperror.KindUnauthorized:
		return http.StatusUnauthorized
	case apperror.KindForbidden:
		return http.StatusForbidden
	case apperror.KindNotFound:
		return http.StatusNotFound
	case apperror.KindConflict:
		return http.StatusConflict
	case apperror.KindUnavailable:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

func decodeJSON(writer http.ResponseWriter, request *http.Request, target any) error {
	if request.Body == nil {
		return apperror.New(apperror.KindValidation, "body_required", "request body is required")
	}
	limitedBody := http.MaxBytesReader(writer, request.Body, 1<<20)
	defer limitedBody.Close()
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	request.Body = limitedBody
	if err := decoder.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			return apperror.New(apperror.KindValidation, "body_required", "request body is required")
		}
		return apperror.Wrap(apperror.KindValidation, "json_invalid", "request body is not valid JSON", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return apperror.New(apperror.KindValidation, "json_trailing_data", "request body must contain a single JSON value")
	}
	return nil
}

func pathInt64(request *http.Request, name string) (int64, error) {
	value, err := strconv.ParseInt(request.PathValue(name), 10, 64)
	if err != nil || value <= 0 {
		return 0, apperror.New(apperror.KindValidation, name+"_invalid", name+" must be a positive integer")
	}
	return value, nil
}

func queryInt(request *http.Request, name string, fallback int) (int, error) {
	value := request.URL.Query().Get(name)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, apperror.New(apperror.KindValidation, name+"_invalid", name+" must be an integer")
	}
	return parsed, nil
}
