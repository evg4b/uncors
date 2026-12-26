package server_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/evg4b/uncors/internal/certs"
	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/server"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/evg4b/uncors/testing/mocks"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func respond(body string) contracts.Handler {
	return infra.HandlerFunc(func(writer contracts.ResponseWriter, _ *contracts.Request) error {
		_, err := io.WriteString(writer, body)

		return err
	})
}

type blocking struct {
	entered  chan struct{}
	release  chan struct{}
	stubborn bool
}

func newBlocking() *blocking {
	return &blocking{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (b *blocking) ServeHTTP(writer contracts.ResponseWriter, request *contracts.Request) error {
	close(b.entered)

	if b.stubborn {
		<-b.release
	} else {
		select {
		case <-b.release:
		case <-request.Context().Done():
			_, err := io.WriteString(writer, "cancelled")

			return err
		}
	}

	_, err := io.WriteString(writer, "slow")

	return err
}

func get(t *testing.T, client *http.Client, url string) (string, error) {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		return "", err
	}

	response, err := client.Do(request)
	if err != nil {
		return "", err
	}

	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)

	return string(body), err
}

func newClient() *http.Client {
	return &http.Client{Transport: &http.Transport{}}
}

func newInstance(t *testing.T) *server.Server {
	t.Helper()

	instance := server.New(mocks.NewCertsManagerMock(t).SetHostsMock.Return(), events.NewBus())

	t.Cleanup(func() {
		assert.NoError(t, instance.Close())
	})

	return instance
}

func target(port int, handler contracts.Handler) server.Target {
	return server.Target{
		Address: hosts.Loopback.Port(port).String(),
		Handler: handler,
	}
}

func TestRestartKeepsUnchangedListeners(t *testing.T) {
	t.Run("connections opened before the restart are served by the new handler", func(t *testing.T) {
		port := testutils.GetFreePort(t)
		instance := newInstance(t)
		client := newClient()
		url := hosts.Loopback.HTTPPort(port).String()

		first := newStub([]server.Target{target(port, respond("first"))})
		require.NoError(t, instance.Apply(t.Context(), first, events.ServerStarted{}))

		body, err := get(t, client, url)
		require.NoError(t, err)
		require.Equal(t, "first", body)

		conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", hosts.Loopback.Port(port).String())
		require.NoError(t, err)

		defer conn.Close()

		second := newStub([]server.Target{target(port, respond("second"))})
		err = instance.Apply(t.Context(), second, events.ServerRestarted{})
		require.NoError(t, err)

		body, err = get(t, client, url)
		require.NoError(t, err)
		assert.Equal(t, "second", body)

		_, err = io.WriteString(conn, "GET / HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: close\r\n\r\n")
		require.NoError(t, err)

		response, err := http.ReadResponse(bufio.NewReader(conn), nil)
		require.NoError(t, err)

		defer response.Body.Close()

		raw, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		assert.Equal(t, "second", string(raw))

		testutils.WaitClosed(t, first.closed)
	})

	t.Run("a restart cuts off in-flight requests", func(t *testing.T) {
		port := testutils.GetFreePort(t)
		publisher := &testutils.EventRecorder{}
		instance := server.New(mocks.NewCertsManagerMock(t).SetHostsMock.Return(), publisher)
		url := hosts.Loopback.HTTPPort(port).String()
		slow := newBlocking()

		t.Cleanup(func() {
			assert.NoError(t, instance.Close())
		})

		first := newStub([]server.Target{target(port, slow)})
		require.NoError(t, instance.Apply(t.Context(), first, events.ServerStarted{}))

		result := make(chan error, 1)

		go func() {
			_, err := get(t, newClient(), url)
			result <- err
		}()

		<-slow.entered

		second := newStub([]server.Target{target(port, respond("second"))})
		err := instance.Apply(t.Context(), second, events.ServerRestarted{})
		require.NoError(t, err)
		require.Error(t, <-result)
		testutils.WaitClosed(t, first.closed)

		body, err := get(t, newClient(), url)
		require.NoError(t, err)
		assert.Equal(t, "second", body)

		completed := publisher.Completed()
		require.Len(t, completed, 2)
		require.ErrorIs(t, completed[0].Err, events.ErrRestarted)
		require.NoError(t, completed[1].Err)
	})

	t.Run("a removed port stops accepting and cuts off its request", func(t *testing.T) {
		ports := testutils.GetFreePorts(t, 2)
		instance := newInstance(t)
		slow := newBlocking()

		first := newStub([]server.Target{target(ports[0], slow)})
		require.NoError(t, instance.Apply(t.Context(), first, events.ServerStarted{}))

		result := make(chan error, 1)

		go func() {
			_, err := get(t, newClient(), hosts.Loopback.HTTPPort(ports[0]).String())
			result <- err
		}()

		<-slow.entered

		second := newStub([]server.Target{target(ports[1], respond("second"))})
		err := instance.Apply(t.Context(), second, events.ServerRestarted{})
		require.NoError(t, err)
		require.Error(t, <-result)

		assert.True(t, testutils.IsPortFree(ports[0]))

		body, err := get(t, newClient(), hosts.Loopback.HTTPPort(ports[1]).String())
		require.NoError(t, err)
		assert.Equal(t, "second", body)

		testutils.WaitClosed(t, first.closed)
	})

	t.Run("shutdown does not wait for the previous targets to drain", func(t *testing.T) {
		port := testutils.GetFreePort(t)
		instance := newInstance(t)
		slow := newBlocking()
		slow.stubborn = true

		defer close(slow.release)

		server.SetShutdownTimeout(instance, time.Minute)

		first := newStub([]server.Target{target(port, slow)})
		require.NoError(t, instance.Apply(t.Context(), first, events.ServerStarted{}))

		go func() {
			_, _ = get(t, newClient(), hosts.Loopback.HTTPPort(port).String())
		}()

		<-slow.entered

		second := newStub([]server.Target{target(port, respond("second"))})
		err := instance.Apply(t.Context(), second, events.ServerRestarted{})
		require.NoError(t, err)

		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()

		require.Error(t, instance.Shutdown(ctx))
		testutils.WaitClosed(t, first.closed)
	})
}

func TestRestartSwitchesSchemeOnTheSamePort(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	fs := afero.NewOsFs()

	certPath, keyPath, err := certs.Generate(fs, filepath.Join(fakeHome, ".config", "uncors"), 10)
	require.NoError(t, err)

	caCert, _, err := certs.Load(fs, certPath, keyPath)
	require.NoError(t, err)

	pool := x509.NewCertPool()
	pool.AddCert(caCert)

	manager := certs.NewManager(fs, events.NoopPublisher{})

	instance := server.New(manager, events.NewBus())

	defer func() {
		assert.NoError(t, instance.Close())
	}()

	port := testutils.GetFreePort(t)
	plain := target(port, respond("plain"))
	secure := target(port, respond("secure"))
	secure.EnableTLS = true
	secure.TLSHosts = []string{"127.0.0.1"}

	httpsClient := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			RootCAs:    pool,
			ServerName: "127.0.0.1",
		},
	}}
	httpURL := hosts.Loopback.HTTPPort(port).String()
	httpsURL := hosts.Loopback.HTTPSPort(port).String()

	require.NoError(t, instance.Apply(t.Context(), newStub([]server.Target{plain}), events.ServerStarted{}))

	body, err := get(t, newClient(), httpURL)
	require.NoError(t, err)
	assert.Equal(t, "plain", body)

	err = instance.Apply(t.Context(), newStub([]server.Target{secure}), events.ServerRestarted{})
	require.NoError(t, err)

	body, err = get(t, httpsClient, httpsURL)
	require.NoError(t, err)
	assert.Equal(t, "secure", body)

	body, err = get(t, newClient(), httpURL)
	require.NoError(t, err)
	assert.Contains(t, body, "HTTP request to an HTTPS server")

	err = instance.Apply(t.Context(), newStub([]server.Target{plain}), events.ServerRestarted{})
	require.NoError(t, err)

	body, err = get(t, newClient(), httpURL)
	require.NoError(t, err)
	assert.Equal(t, "plain", body)
}
