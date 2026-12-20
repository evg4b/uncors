package infra_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/server"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/log"
)

var errHandler = errors.New("handler failed")

func TestHandleErrorLogsFailures(t *testing.T) {
	serve := func(t *testing.T, ctx context.Context) ([]testutils.LogRecord, any) {
		t.Helper()

		recorded := testutils.Telemetry(t)
		request := httptest.NewRequestWithContext(ctx, http.MethodGet, "http://localhost:8080/api", nil)

		var recovered any

		func() {
			defer func() {
				recovered = recover()
			}()

			infra.HandleError(server.NewResponseRecorder(httptest.NewRecorder()), request, errHandler)
		}()

		return recorded.Records(), recovered
	}

	t.Run("handler error", func(t *testing.T) {
		records, recovered := serve(t, t.Context())

		assert.Nil(t, recovered)

		require.Len(t, records, 1)
		assert.Equal(t, log.SeverityError, records[0].Severity)
		assert.Equal(t, "request failed", records[0].Message)
		assert.Equal(t, map[string]string{
			"method": http.MethodGet,
			"url":    "http://localhost:8080/api",
			"error":  errHandler.Error(),
		}, records[0].Attrs)
	})

	t.Run("cancelled request", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		records, recovered := serve(t, ctx)

		assert.Equal(t, http.ErrAbortHandler, recovered)
		require.Len(t, records, 1)
		assert.Equal(t, log.SeverityDebug, records[0].Severity)
		assert.Equal(t, "request cancelled by the client", records[0].Message)
	})
}
