package options

import (
	"net/http"
	"strings"

	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/tracking"

	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/internal/infra"
)

//go:generate go tool options-gen -from-struct=Middleware -out-setter-name=MiddlewareOption
type Middleware struct {
	headers map[string]string
	code    int
}

func (m *Middleware) ServeHTTP(resp contracts.ResponseWriter, req *contracts.Request, next contracts.Next) error {
	if !strings.EqualFold(req.Method, http.MethodOptions) {
		return next(resp, req)
	}

	tracking.Claim(req.Context(), events.HandlerOptions)

	m.handle(resp, req)

	return nil
}

func (m *Middleware) handle(resp http.ResponseWriter, req *http.Request) {
	if tracking.OriginRejected(req.Context()) {
		infra.WithholdCORSHeaders(resp.Header())
		resp.WriteHeader(http.StatusForbidden)

		return
	}

	infra.WriteCORSHeadersForOptions(resp.Header(), req.Header)

	for key, value := range m.headers {
		resp.Header().Set(key, value)
	}

	resp.WriteHeader(helpers.NormalizeStatusCode(m.code))
}
