//go:build integration

package reload_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	interruptWait = 3 * time.Second
	interruptTick = 5 * time.Millisecond
)

func endlessBody(t *testing.T) io.Reader {
	t.Helper()

	reader, writer := io.Pipe()

	t.Cleanup(func() { _ = writer.Close() })

	go func() {
		_, _ = io.WriteString(writer, "part")
	}()

	return reader
}

func (p *proxy) send(t *testing.T, method, url string, body io.Reader) <-chan error {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), method, url, body)
	require.NoError(t, err)

	failed := make(chan error, 1)

	go func() {
		response, err := p.client.Do(request)
		if err == nil {
			_, err = io.Copy(io.Discard, response.Body)
			_ = response.Body.Close()
		}

		failed <- err
	}()

	return failed
}

func (p *proxy) started() int {
	count := 0

	for _, event := range p.Events() {
		if _, ok := event.(events.RequestStarted); ok {
			count++
		}
	}

	return count
}

func (p *proxy) completed() []events.RequestCompleted {
	var completed []events.RequestCompleted

	for _, event := range p.Events() {
		if typed, ok := event.(events.RequestCompleted); ok {
			completed = append(completed, typed)
		}
	}

	return completed
}

func TestReloadInterruptsEveryHandler(t *testing.T) {
	entered := make(chan struct{}, 1)
	cancelled := make(chan struct{}, 1)

	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/waiting":
			_, _ = io.Copy(io.Discard, request.Body)

			entered <- struct{}{}

			<-request.Context().Done()
		case "/streaming":
			_, _ = io.WriteString(writer, "data: first\n\n")
			_ = http.NewResponseController(writer).Flush()

			entered <- struct{}{}

			<-request.Context().Done()
		case "/uploading":
			_, _ = io.ReadFull(request.Body, make([]byte, len("part")))

			entered <- struct{}{}

			_, _ = io.Copy(io.Discard, request.Body)
		}

		cancelled <- struct{}{}
	}))
	t.Cleanup(upstream.Close)

	tests := []struct {
		name    string
		method  string
		path    string
		body    func(t *testing.T) io.Reader
		handler events.HandlerKind
	}{
		{name: "a delayed mock", method: http.MethodGet, path: "/mock", handler: events.HandlerMock},
		{
			name:    "a delayed mock with an unread body",
			method:  http.MethodPost,
			path:    "/mock",
			body:    func(*testing.T) io.Reader { return strings.NewReader("unread") },
			handler: events.HandlerMock,
		},
		{
			name:    "a delayed mock with an unfinished upload",
			method:  http.MethodPost,
			path:    "/mock",
			body:    endlessBody,
			handler: events.HandlerMock,
		},
		{name: "an endless script", method: http.MethodGet, path: "/script", handler: events.HandlerScript},
		{
			name:    "a proxied request waiting for the upstream",
			method:  http.MethodPost,
			path:    "/waiting",
			body:    func(*testing.T) io.Reader { return strings.NewReader("sent") },
			handler: events.HandlerProxy,
		},
		{name: "a proxied stream", method: http.MethodGet, path: "/streaming", handler: events.HandlerProxy},
		{
			name:    "a proxied upload",
			method:  http.MethodPost,
			path:    "/uploading",
			body:    endlessBody,
			handler: events.HandlerProxy,
		},
	}

	for _, scheme := range []string{"http", "https"} {
		for _, testCase := range tests {
			t.Run(scheme+" "+testCase.name, func(t *testing.T) {
				port := testutils.GetFreePort(t)
				cfg := configuration(config.Mapping{
					From: hosts.Parse(url(scheme, port, "")),
					To:   hosts.Parse(upstream.URL),
					Mocks: config.Mocks{{
						Matcher:  config.RequestMatcher{Path: "/mock"},
						Response: config.Response{Code: http.StatusOK, Raw: "late", Delay: time.Minute},
					}},
					Scripts: config.Scripts{{
						Matcher: config.RequestMatcher{Path: "/script"},
						Script:  config.InlineScript(`while true do end`),
						Config:  config.ScriptConfig{Timeout: time.Minute},
					}},
				})
				instance := start(t, nil, cfg)

				var body io.Reader = http.NoBody
				if testCase.body != nil {
					body = testCase.body(t)
				}

				failed := instance.send(t, testCase.method, url(scheme, port, testCase.path), body)

				proxied := testCase.handler == events.HandlerProxy
				if proxied {
					testutils.WaitClosed(t, entered)
				}

				require.Eventually(t, func() bool { return instance.started() == 1 }, interruptWait, interruptTick)

				instance.Restart(t, cfg)

				require.Eventually(t, func() bool { return len(instance.completed()) == 1 }, interruptWait, interruptTick)

				if closer, ok := body.(io.Closer); ok {
					require.NoError(t, closer.Close())
				}

				require.Error(t, <-failed)

				completed := instance.completed()[0]
				assert.Equal(t, testCase.handler, completed.Handler)
				assert.True(t, completed.Data.Cancelled)
				require.ErrorIs(t, completed.Err, events.ErrRestarted)

				if proxied {
					testutils.WaitClosed(t, cancelled)
				}
			})
		}
	}
}

func TestReloadInterruptsAllRequestsAtOnce(t *testing.T) {
	const count = 20

	port := testutils.GetFreePort(t)
	delayed := config.Mapping{
		From: hosts.Localhost.HTTPPort(port),
		To:   hosts.Parse("http://127.0.0.1:1"),
		Mocks: config.Mocks{{
			Matcher:  config.RequestMatcher{Path: "/mock"},
			Response: config.Response{Code: http.StatusOK, Raw: "late", Delay: time.Minute},
		}},
	}
	instance := start(t, nil, configuration(delayed))

	address := url("http", port, "/mock")

	failures := make([]<-chan error, 0, count)
	for range count {
		failures = append(failures, instance.send(t, http.MethodPost, address, strings.NewReader("unread")))
	}

	require.Eventually(t, func() bool { return instance.started() == count }, interruptWait, interruptTick)

	delayed.Mocks = config.Mocks{{
		Matcher:  config.RequestMatcher{Path: "/mock"},
		Response: config.Response{Code: http.StatusOK, Raw: "instant"},
	}}
	instance.Restart(t, configuration(delayed))

	require.Eventually(t, func() bool { return len(instance.completed()) == count }, interruptWait, interruptTick)

	for _, failed := range failures {
		require.Error(t, <-failed)
	}

	for _, completed := range instance.completed() {
		require.ErrorIs(t, completed.Err, events.ErrRestarted)
	}

	code, body, err := instance.get(t, address)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "instant", body)
}
