//go:build integration

package reload_test

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/evg4b/uncors/testing/integration"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func occupy(t *testing.T, port int) {
	t.Helper()

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp",
		net.JoinHostPort(config.ListenAddress(), strconv.Itoa(port)))
	require.NoError(t, err)

	t.Cleanup(func() { _ = listener.Close() })
}

func TestReloadIssuesCertificatesOnlyForMappedHosts(t *testing.T) {
	backend := integration.NewBackend(t, nil)
	ports := testutils.GetFreePorts(t, 2)

	secure := func(names ...string) *config.UncorsConfig {
		cfg := configuration()
		for _, name := range names {
			cfg.Mappings = append(cfg.Mappings, config.Mapping{
				From: hosts.Parse("https://" + name + ":" + strconv.Itoa(ports[0])),
				To:   backend.AsHost(),
			})
		}

		return cfg
	}

	instance := start(t, backend, secure("one.local"))

	assertServed := func(t *testing.T, name string) {
		t.Helper()

		code, _, err := instance.get(t, "https://"+name+":"+strconv.Itoa(ports[0])+"/")
		require.NoError(t, err, name)
		assert.Equal(t, http.StatusOK, code, name)
	}
	assertRejected := func(t *testing.T, name string) {
		t.Helper()

		_, _, err := instance.get(t, "https://"+name+":"+strconv.Itoa(ports[0])+"/")
		require.ErrorContains(t, err, "tls:", name)
	}

	assertServed(t, "one.local")
	assertRejected(t, "two.local")

	instance.Restart(t, secure("one.local", "two.local"))

	assertServed(t, "one.local")
	assertServed(t, "two.local")

	occupy(t, ports[1])

	failing := secure("three.local")
	failing.Mappings = append(failing.Mappings, mapping("http", ports[1], backend))
	require.Error(t, instance.TryRestart(t, failing))

	assertServed(t, "one.local")
	assertServed(t, "two.local")
	assertRejected(t, "three.local")

	instance.Restart(t, secure("two.local"))

	assertServed(t, "two.local")
	assertRejected(t, "one.local")
}

func TestReloadReusesUpstreamConnections(t *testing.T) {
	var (
		opened atomic.Int32
		once   sync.Once
	)

	closed := make(chan struct{})

	upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusOK)
	}))
	upstream.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			opened.Add(1)
		}

		if state == http.StateClosed {
			once.Do(func() { close(closed) })
		}
	}

	upstream.Start()
	t.Cleanup(upstream.Close)

	port := testutils.GetFreePort(t)
	proxied := config.Mapping{
		From: hosts.Localhost.HTTPPort(port),
		To:   hosts.Parse(upstream.URL),
	}
	instance := start(t, nil, configuration(proxied))

	assertServed := func(t *testing.T) {
		t.Helper()

		code, _, err := instance.get(t, url("http", port, "/"))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, code)
	}

	assertServed(t)
	instance.Restart(t, configuration(proxied))
	assertServed(t)

	assert.Equal(t, int32(1), opened.Load(), "a reload with the same proxy reuses the upstream connection")

	changed := configuration(proxied)
	changed.Proxy = "http://127.0.0.1:1"
	instance.Restart(t, changed)

	testutils.WaitClosed(t, closed)
}

func TestReloadPublishesLifecycleEvents(t *testing.T) {
	backend := integration.NewBackend(t, nil)
	ports := testutils.GetFreePorts(t, 3)
	instance := start(t, backend, configuration(mapping("http", ports[0], backend)))

	occupy(t, ports[1])
	require.Error(t, instance.TryRestart(t, configuration(mapping("http", ports[1], backend))))

	instance.Restart(t, configuration(mapping("http", ports[2], backend)))

	source := func(mappings fmt.Stringer) string {
		from, _, _ := strings.Cut(mappings.String(), " => ")

		return from
	}
	announced := func() []string {
		var received []string

		for _, event := range instance.Events() {
			switch event := event.(type) {
			case events.ServerStarted:
				received = append(received, "started "+source(event.Mappings))
			case events.ServerRestarted:
				received = append(received, "restarted "+source(event.Mappings))
			}
		}

		return received
	}

	require.Eventually(t, func() bool { return len(announced()) > 1 }, time.Second, 10*time.Millisecond)
	assert.Equal(t, []string{
		"started " + url("http", ports[0], ""),
		"restarted " + url("http", ports[2], ""),
	}, announced(), "a failed reload announces nothing")
}

func TestReloadDiscardsHAROfAFailedReload(t *testing.T) {
	const (
		currentFile = "/current.har"
		failedFile  = "/failed.har"
	)

	backend := integration.NewBackend(t, func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(writer, "ok")
	})
	ports := testutils.GetFreePorts(t, 2)
	recording := func(file string) config.Mapping {
		recorded := mapping("http", ports[0], backend)
		recorded.HAR = config.HARConfig{File: file}

		return recorded
	}
	instance := start(t, backend, configuration(recording(currentFile)))

	_, _, err := instance.get(t, url("http", ports[0], "/before"))
	require.NoError(t, err)

	occupy(t, ports[1])

	for _, file := range []string{failedFile, currentFile} {
		require.Error(t, instance.TryRestart(t, configuration(recording(file), mapping("http", ports[1], backend))))
	}

	_, _, err = instance.get(t, url("http", ports[0], "/after"))
	require.NoError(t, err)

	instance.Shutdown(t)

	data, err := afero.ReadFile(instance.FS, currentFile)
	require.NoError(t, err)
	assert.Contains(t, string(data), "/before", "the recording made before the failed reload is kept")
	assert.Contains(t, string(data), "/after", "the recording goes on after the failed reload")

	exists, err := afero.Exists(instance.FS, failedFile)
	require.NoError(t, err)
	assert.False(t, exists, "a configuration that never served leaves no file")
}
