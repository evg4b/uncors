package server

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/telemetry"
	"github.com/evg4b/uncors/internal/tracking"
	"go.opentelemetry.io/otel/trace"
)

var errHandlerPanicked = errors.New("handler panicked")

type pipeline struct {
	publisher events.Publisher
	nextID    atomic.Uint64
}

func (p *pipeline) handle(
	handler http.Handler,
	tracked *requests,
	writer http.ResponseWriter,
	request *http.Request,
) {
	helpers.NormalizeRequest(request)

	requestID := p.nextID.Add(1)
	rec := NewResponseRecorder(writer, WithRequests(tracked))

	// The span is started before the scope so the scope's context carries it.
	ctx, span := telemetry.StartServer(request.Context(), "HTTP")
	defer span.End()

	if span.IsRecording() {
		annotateRequest(span, request, requestID)
		rec.Header().Set(telemetry.TraceIDHeader, span.SpanContext().TraceID().String())
	}

	telemetry.RequestStarted(ctx)

	ctx, scope := tracking.Begin(ctx, p.publisher, requestID, request, rec.startedAt)
	request = request.WithContext(ctx)

	defer func() {
		abort := recoverHandler(rec, request, recover())

		if tracked != nil && tracked.interrupted.Load() {
			tracking.Fail(ctx, events.ErrRestarted)
		}

		finishRequest(span, scope, rec, request)
		rec.releaseHijacked()

		if abort {
			panic(http.ErrAbortHandler)
		}
	}()

	handler.ServeHTTP(rec, request)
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

	if telemetry.Enabled() {
		telemetry.Error(ctx, "handler panicked",
			slog.String("method", request.Method),
			slog.String("url", helpers.LogURL(request.URL)),
			telemetry.Err(err),
			slog.String("stack", string(debug.Stack())),
		)
	}

	tracking.Fail(ctx, err)

	if ctx.Err() != nil || infra.ResponseStarted(rec) {
		return true
	}

	infra.HTTPError(rec, request, err)

	return false
}

func finishRequest(span trace.Span, scope *tracking.Scope, rec *ResponseRecorder, request *http.Request) {
	ctx := request.Context()

	data := &contracts.RequestData{
		Method:    request.Method,
		URL:       request.URL,
		Header:    request.Header,
		Code:      helpers.NormalizeStatusCode(rec.StatusCode()),
		Cancelled: ctx.Err() != nil,
	}

	if span.IsRecording() {
		annotateResponse(span, data, rec.Header(), rec.Written())
	}

	if telemetry.Enabled() {
		telemetry.RequestFinished(ctx, telemetry.RequestMetrics{
			Method:        request.Method,
			Handler:       scope.Handler().String(),
			Status:        data.Code,
			Cancelled:     data.Cancelled,
			Duration:      time.Since(rec.startedAt),
			ResponseBytes: rec.Written(),
		})
	}

	scope.Finish(data)
}
