package server

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/tracking"
)

var errHandlerPanicked = errors.New("handler panicked")

func (s *Server) handleRequest(route *route, writer http.ResponseWriter, request *contracts.Request) {
	helpers.NormalizeRequest(request)

	rec := NewResponseRecorder(writer)
	requestID := s.nextID.Add(1)

	ctx, scope := tracking.Begin(request.Context(), s.publisher, requestID, request, rec.startedAt)
	request = request.WithContext(ctx)

	defer func() {
		abort := recoverHandler(rec, request, recover())

		if route.requests != nil && route.requests.interrupted.Load() {
			tracking.Fail(ctx, events.ErrRestarted)
		}

		finishRequest(scope, rec, request)

		if abort {
			panic(http.ErrAbortHandler)
		}
	}()

	err := route.handler.ServeHTTP(rec, request)
	if err != nil {
		infra.HandleError(rec, request, err)
	}
}

func recoverHandler(rec *ResponseRecorder, request *http.Request, recovered any) bool {
	if recovered == nil {
		return false
	}

	recoveredErr, isErr := recovered.(error)
	if isErr && errors.Is(recoveredErr, http.ErrAbortHandler) {
		return true
	}

	err := fmt.Errorf("%w: %v", errHandlerPanicked, recovered)
	ctx := request.Context()

	tracking.Fail(ctx, err)

	if ctx.Err() != nil || infra.ResponseStarted(rec) {
		return true
	}

	infra.HTTPError(rec, request, err)

	return false
}

func finishRequest(scope *tracking.Scope, rec *ResponseRecorder, request *http.Request) {
	scope.Finish(&contracts.RequestData{
		Method:    request.Method,
		URL:       request.URL,
		Header:    request.Header,
		Code:      helpers.NormalizeStatusCode(rec.StatusCode()),
		Cancelled: request.Context().Err() != nil,
	})
}
