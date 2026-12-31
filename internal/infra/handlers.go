package infra

import (
	"net/http"

	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/tracking"
)

type HandlerFunc func(contracts.ResponseWriter, *contracts.Request) error

func (f HandlerFunc) ServeHTTP(w contracts.ResponseWriter, r *contracts.Request) error {
	return f(w, r)
}

func HandleError(writer contracts.ResponseWriter, request *http.Request, err error) {
	tracking.Fail(request.Context(), err)
	HTTPError(writer, request, err)
}
