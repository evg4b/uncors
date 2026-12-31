package server_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/generation"
	"github.com/evg4b/uncors/internal/handler/proxy"
	"github.com/evg4b/uncors/internal/handler/router"
	"github.com/evg4b/uncors/internal/server"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/evg4b/uncors/testing/mocks"
	"github.com/samber/lo"
	"github.com/spf13/afero"
)

type stubTransport struct{}

func (stubTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{},
		// A transport's body has no WriteTo, so io.Copy gets no fast path.
		Body:    io.NopCloser(struct{ io.Reader }{strings.NewReader("ok")}),
		Request: request,
	}, nil
}

type stubProxyFactory struct {
	*generation.Generation
}

func (stubProxyFactory) ProxyHandler() contracts.Handler {
	return new(proxy.NewHandler(
		&http.Client{Transport: stubTransport{}},
	))
}

func benchmarkRequest(b *testing.B) {
	b.Helper()

	benchmarkMapping(b, config.Mapping{
		From: hosts.Localhost.HTTP(),
		To:   hosts.Github.HTTPS(),
	})
}

func benchmarkMapping(b *testing.B, mapping config.Mapping) {
	b.Helper()

	mappings := config.Mappings{mapping}

	factory := lo.Must(generation.NewGeneration(
		generation.WithFs(afero.NewMemMapFs()),
		generation.WithUncorsConfig(&config.UncorsConfig{}),
	))

	b.Cleanup(func() { _ = factory.Close() })

	handler := lo.Must(router.NewRouter(mappings, &stubProxyFactory{Generation: factory}))
	instance := server.New(mocks.NewCertsManagerMock(b), events.NoopPublisher{})

	b.ReportAllocs()

	for b.Loop() {
		request := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "http://localhost/api/users?page=1", nil)
		server.HandleRequest(instance, handler, httptest.NewRecorder(), request)
	}
}

func BenchmarkRequest(b *testing.B) {
	benchmarkRequest(b)
}

func BenchmarkRequestRewriteHost(b *testing.B) {
	benchmarkMapping(b, config.Mapping{
		From: hosts.Localhost.HTTP(),
		To:   hosts.Github.HTTPS(),
		Rewrites: config.Rewrites{{
			From: "/api/users",
			To:   "/users",
			Host: hosts.Parse("https://api.github.com"),
		}},
	})
}
