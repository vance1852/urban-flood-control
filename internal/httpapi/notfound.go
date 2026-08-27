package httpapi

import (
	"net/http"

	"github.com/vance1852/urban-flood-control/internal/apperror"
)

func methodNotAllowed(writer http.ResponseWriter, request *http.Request, allowed ...string) {
	for _, method := range allowed {
		writer.Header().Add("Allow", method)
	}
	writeError(writer, request, apperror.New(apperror.KindValidation, "method_not_allowed", "HTTP method is not allowed for this resource"))
}
