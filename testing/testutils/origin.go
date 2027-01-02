package testutils

import (
	"net/http"
	"testing"
	"time"

	"github.com/evg4b/uncors/internal/events"
)

func RejectOrigin(t *testing.T, request *http.Request) *http.Request {
	t.Helper()

	ctx, _ := events.Begin(request.Context(), events.NoopPublisher{}, 1, request, time.Now())
	events.RejectOrigin(ctx)

	return request.WithContext(ctx)
}
