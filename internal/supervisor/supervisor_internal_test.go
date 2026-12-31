package supervisor

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/evg4b/uncors/internal/certs"
	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/frontends"
	"github.com/evg4b/uncors/internal/server"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

var errFrontend = errors.New("frontend failed")

type frontendFunc func(subscription *events.Subscription, commands chan<- events.Command) error

func (f frontendFunc) Run(subscription *events.Subscription, commands chan<- events.Command) error {
	return f(subscription, commands)
}

func (f frontendFunc) OnSignal(os.Signal) {}

type environment struct {
	fs         afero.Fs
	configPath string
	port       string
}

func newEnvironment(t *testing.T) environment {
	t.Helper()

	port := testutils.GetFreePort(t)
	data, err := yaml.Marshal(&config.UncorsConfig{
		Mappings: config.Mappings{{
			From: hosts.Localhost.HTTPPort(port),
			To:   hosts.Localhost.HTTP(),
		}},
		Config: config.AppConfig{
			Cache: config.CacheConfig{
				ExpirationTime: config.DefaultExpirationTime,
				MaxSize:        config.DefaultMaxSize,
				Methods:        []string{http.MethodGet},
			},
		},
	})
	require.NoError(t, err)

	env := environment{
		fs:         afero.NewMemMapFs(),
		configPath: filepath.Join(t.TempDir(), "config.yaml"),
		port:       strconv.Itoa(port),
	}
	require.NoError(t, afero.WriteFile(env.fs, env.configPath, data, 0o600))

	return env
}

func (e environment) supervise(ctx context.Context, frontend frontends.Frontend) error {
	manager := new(config.NewManager(
		config.WithFs(e.fs),
		config.WithConfigPath(e.configPath),
		config.WithRequiredConfig(true),
	))
	defer manager.Close()

	bus := events.NewBus()
	defer bus.Close()

	supervisor := NewSupervisor(
		WithFs(e.fs),
		WithConfigManager(manager),
		WithBus(bus),
		WithServer(server.New(certs.NewManager(e.fs, bus), bus)),
		WithFrontend(frontend),
	)

	return supervisor.Supervise(ctx)
}

func collect(subscription *events.Subscription) []events.Event {
	var received []events.Event
	for event := range subscription.Events() {
		received = append(received, event)
	}

	return received
}

func eventTypes(received []events.Event) []string {
	types := make([]string, 0, len(received))
	for _, event := range received {
		switch event.(type) {
		case events.ServerStarted:
			types = append(types, "started")
		case events.ServerRestarted:
			types = append(types, "restarted")
		case events.ServerStopped:
			types = append(types, "stopped")
		case events.ReloadFailed:
			types = append(types, "reload-failed")
		}
	}

	return types
}

func waitFor[T events.Event](t *testing.T, subscription *events.Subscription, received *[]events.Event) bool {
	t.Helper()

	for event := range subscription.Events() {
		*received = append(*received, event)
		if _, ok := event.(T); ok {
			return true
		}
	}

	t.Errorf("subscription closed before %T arrived", *new(T))

	return false
}

func TestSuperviseRestartsAndStops(t *testing.T) {
	env := newEnvironment(t)

	var received []events.Event

	frontend := func(subscription *events.Subscription, commands chan<- events.Command) error {
		if !waitFor[events.ServerStarted](t, subscription, &received) {
			return nil
		}

		commands <- events.Restart{}

		if !waitFor[events.ServerRestarted](t, subscription, &received) {
			return nil
		}

		commands <- events.Shutdown{}

		received = append(received, collect(subscription)...)

		return nil
	}

	require.NoError(t, env.supervise(t.Context(), frontendFunc(frontend)))
	assert.Equal(t, []string{"started", "restarted", "stopped"}, eventTypes(received))
}

func TestSuperviseKeepsServingOnInvalidReload(t *testing.T) {
	env := newEnvironment(t)

	var received []events.Event

	frontend := func(subscription *events.Subscription, commands chan<- events.Command) error {
		if !waitFor[events.ServerStarted](t, subscription, &received) {
			return nil
		}

		err := afero.WriteFile(env.fs, env.configPath, []byte("mappings: []\n"), 0o600)
		if err != nil {
			t.Error(err)

			return nil
		}

		commands <- events.Restart{}

		if !waitFor[events.ReloadFailed](t, subscription, &received) {
			return nil
		}

		conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", net.JoinHostPort("127.0.0.1", env.port))
		if assert.NoError(t, err, "the previous config must keep serving") {
			_ = conn.Close()
		}

		commands <- events.Shutdown{}

		received = append(received, collect(subscription)...)

		return nil
	}

	require.NoError(t, env.supervise(t.Context(), frontendFunc(frontend)))
	assert.Equal(t, []string{"started", "reload-failed", "stopped"}, eventTypes(received))
}

func TestSuperviseStopsWhenFrontendExits(t *testing.T) {
	env := newEnvironment(t)

	frontend := func(subscription *events.Subscription, _ chan<- events.Command) error {
		var received []events.Event
		if !waitFor[events.ServerStarted](t, subscription, &received) {
			return nil
		}

		return errFrontend
	}

	err := env.supervise(t.Context(), frontendFunc(frontend))
	require.ErrorIs(t, err, errFrontend)

	assert.Eventually(t, func() bool {
		conn, dialErr := (&net.Dialer{}).DialContext(t.Context(), "tcp", net.JoinHostPort("127.0.0.1", env.port))
		if dialErr != nil {
			return true
		}

		_ = conn.Close()

		return false
	}, time.Second, 20*time.Millisecond, "the listener must be closed")
}

func TestSuperviseStopsOnContextCancellation(t *testing.T) {
	env := newEnvironment(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var received []events.Event

	frontend := func(subscription *events.Subscription, _ chan<- events.Command) error {
		if !waitFor[events.ServerStarted](t, subscription, &received) {
			return nil
		}

		cancel()

		received = append(received, collect(subscription)...)

		return nil
	}

	require.NoError(t, env.supervise(ctx, frontendFunc(frontend)))
	assert.Equal(t, []string{"started", "stopped"}, eventTypes(received))
}

func TestSuperviseReportsFailedStart(t *testing.T) {
	env := newEnvironment(t)

	listener, err := (&net.ListenConfig{}).Listen(
		t.Context(), "tcp4", net.JoinHostPort("127.0.0.1", env.port),
	)
	require.NoError(t, err)

	defer listener.Close()

	var received []events.Event

	frontend := func(subscription *events.Subscription, _ chan<- events.Command) error {
		received = collect(subscription)

		return nil
	}

	require.ErrorContains(t, env.supervise(t.Context(), frontendFunc(frontend)), "cannot listen on port")
	assert.Empty(t, eventTypes(received))
}

func TestSuperviseReloadsOnFileChange(t *testing.T) {
	env := newEnvironment(t)
	data, err := afero.ReadFile(env.fs, env.configPath)
	require.NoError(t, err)

	env.fs = afero.NewOsFs()
	require.NoError(t, afero.WriteFile(env.fs, env.configPath, data, 0o600))

	var received []events.Event

	frontend := func(subscription *events.Subscription, commands chan<- events.Command) error {
		if !waitFor[events.ServerStarted](t, subscription, &received) {
			return nil
		}

		err := afero.WriteFile(env.fs, env.configPath, data, 0o600)
		if err != nil {
			t.Error(err)

			return nil
		}

		waitFor[events.ServerRestarted](t, subscription, &received)

		commands <- events.Shutdown{}

		collect(subscription)

		return nil
	}

	require.NoError(t, env.supervise(t.Context(), frontendFunc(frontend)))
}

func TestSuperviseServesWhenTheConfigCannotBeWatched(t *testing.T) {
	env := newEnvironment(t)
	data, err := afero.ReadFile(env.fs, env.configPath)
	require.NoError(t, err)

	env.configPath = filepath.Join(t.TempDir(), "missing", "config.yaml")
	require.NoError(t, afero.WriteFile(env.fs, env.configPath, data, 0o600))

	var received []events.Event

	frontend := func(subscription *events.Subscription, commands chan<- events.Command) error {
		waitFor[events.ServerStarted](t, subscription, &received)

		commands <- events.Shutdown{}

		received = append(received, collect(subscription)...)

		return nil
	}

	require.NoError(t, env.supervise(t.Context(), frontendFunc(frontend)))
	assert.Equal(t, []string{"started", "stopped"}, eventTypes(received))

	notice, ok := received[0].(events.Notice)
	require.True(t, ok)
	assert.Equal(t, events.NoticeError, notice.Level)
	assert.Contains(t, notice.Text, "Failed to watch config file")
}

func TestSuperviseReturnsLoadErrorsBeforeTheFrontendStarts(t *testing.T) {
	env := newEnvironment(t)
	env.configPath = "/missing.yaml"

	frontend := func(*events.Subscription, chan<- events.Command) error {
		t.Error("the frontend must not start")

		return nil
	}

	require.ErrorContains(t, env.supervise(t.Context(), frontendFunc(frontend)), "failed to read config file")
}

func TestSuperviseReportsAConfigurationItCannotBuild(t *testing.T) {
	env := newEnvironment(t)
	content := "mappings:\n  - from: http://{x}.{x}.localhost:" + env.port + "\n    to: http://localhost\n"
	require.NoError(t, afero.WriteFile(env.fs, env.configPath, []byte(content), 0o600))

	var received []events.Event

	frontend := func(subscription *events.Subscription, _ chan<- events.Command) error {
		received = collect(subscription)

		return nil
	}

	err := env.supervise(t.Context(), frontendFunc(frontend))
	require.ErrorContains(t, err, "failed to configure url mappings")
	assert.Empty(t, eventTypes(received))

	port, err := strconv.Atoi(env.port)
	require.NoError(t, err)
	assert.True(t, testutils.IsPortFree(port))
}

type blockingFs struct {
	afero.Fs

	path    string
	armed   atomic.Bool
	entered chan struct{}
	release chan struct{}
}

func (f *blockingFs) Open(name string) (afero.File, error) {
	if name == f.path && f.armed.CompareAndSwap(true, false) {
		close(f.entered)
		<-f.release
	}

	return f.Fs.Open(name)
}

func TestSuperviseDoesNotWaitForReload(t *testing.T) {
	stops := map[string]func(t *testing.T, commands chan<- events.Command){
		"shutdown command": func(_ *testing.T, commands chan<- events.Command) {
			commands <- events.Shutdown{}
		},
		"SIGINT": func(t *testing.T, _ chan<- events.Command) {
			t.Helper()

			assert.NoError(t, syscall.Kill(syscall.Getpid(), syscall.SIGINT))
		},
	}

	for name, stop := range stops {
		t.Run(name, func(t *testing.T) {
			env := newEnvironment(t)
			fs := &blockingFs{
				Fs:      env.fs,
				path:    env.configPath,
				entered: make(chan struct{}),
				release: make(chan struct{}),
			}
			env.fs = fs

			release := sync.OnceFunc(func() { close(fs.release) })
			defer release()

			var received []events.Event

			frontend := func(subscription *events.Subscription, commands chan<- events.Command) error {
				if !waitFor[events.ServerStarted](t, subscription, &received) {
					return errFrontend
				}

				fs.armed.Store(true)

				commands <- events.Restart{}

				<-fs.entered

				stop(t, commands)

				received = append(received, collect(subscription)...)

				return nil
			}

			done := make(chan error, 1)

			go func() {
				done <- env.supervise(t.Context(), frontendFunc(frontend))
			}()

			select {
			case err := <-done:
				require.NoError(t, err)
			case <-time.After(5 * time.Second):
				t.Fatal("supervise waited for the reload to finish")
			}

			assert.Equal(t, []string{"started", "stopped"}, eventTypes(received))

			port, err := strconv.Atoi(env.port)
			require.NoError(t, err)
			assert.True(t, testutils.IsPortFree(port))

			release()

			assert.Never(t, func() bool { return !testutils.IsPortFree(port) },
				200*time.Millisecond, 10*time.Millisecond, "a reload finished after the shutdown must not listen again")
		})
	}
}
