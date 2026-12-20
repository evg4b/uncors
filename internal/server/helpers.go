package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/telemetry"
	"github.com/evg4b/uncors/internal/tracking"
	"go.opentelemetry.io/otel/trace"
)

func withConn(ctx context.Context, conn net.Conn) context.Context {
	if tlsConn, ok := conn.(*tls.Conn); ok {
		conn = tlsConn.NetConn()
	}

	return context.WithValue(ctx, connKey{}, conn)
}

func abort(retiring []*requests) {
	for _, previous := range retiring {
		previous.abort()
	}
}

func closeListeners(listeners map[listenerKey]*portListener) {
	for _, portListener := range listeners {
		_ = portListener.closeListener()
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
