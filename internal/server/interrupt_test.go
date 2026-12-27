package server_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/server"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/evg4b/uncors/testing/mocks"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type reply struct {
	body string
	err  error
}

func postUnread(t *testing.T, port int) <-chan reply {
	t.Helper()

	replies := make(chan reply, 1)

	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost,
		hosts.Loopback.HTTPPort(port).String(), strings.NewReader("unread"))
	require.NoError(t, err)

	go func() {
		response, err := newClient().Do(request)
		if err != nil {
			replies <- reply{err: err}

			return
		}

		defer response.Body.Close()

		body, err := io.ReadAll(response.Body)
		replies <- reply{body: string(body), err: err}
	}()

	return replies
}

func TestRequestsWithAnUnreadBodyAreInterrupted(t *testing.T) {
	tests := []struct {
		name     string
		expected error
		stop     func(t *testing.T, instance *server.Server, ports []int) error
	}{
		{
			name:     "by a reload that keeps the port",
			expected: events.ErrRestarted,
			stop: func(t *testing.T, instance *server.Server, ports []int) error {
				t.Helper()

				next := newStub([]server.Target{target(ports[0], respond("next"))})

				return instance.Apply(t.Context(), next, events.ServerRestarted{})
			},
		},
		{
			name:     "by a reload that removes the port",
			expected: events.ErrRestarted,
			stop: func(t *testing.T, instance *server.Server, ports []int) error {
				t.Helper()

				next := newStub([]server.Target{target(ports[1], respond("next"))})

				return instance.Apply(t.Context(), next, events.ServerRestarted{})
			},
		},
		{
			name: "by a shutdown",
			stop: func(t *testing.T, instance *server.Server, _ []int) error {
				t.Helper()

				return instance.Shutdown(t.Context())
			},
		},
		{
			name: "by a close",
			stop: func(t *testing.T, instance *server.Server, _ []int) error {
				t.Helper()

				return instance.Close()
			},
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			ports := testutils.GetFreePorts(t, 2)
			publisher := &testutils.EventRecorder{}
			instance := server.New(mocks.NewCertsManagerMock(t).SetHostsMock.Return(), publisher)
			slow := newBlocking()

			t.Cleanup(func() {
				assert.NoError(t, instance.Close())
			})

			server.SetShutdownTimeout(instance, time.Minute)

			current := newStub([]server.Target{target(ports[0], slow)})
			require.NoError(t, instance.Apply(t.Context(), current, events.ServerStarted{}))

			replies := postUnread(t, ports[0])

			<-slow.entered

			stopped := make(chan error, 1)

			go func() {
				stopped <- testCase.stop(t, instance, ports)
			}()

			testutils.WaitClosed(t, current.closed)
			require.NoError(t, <-stopped)
			require.Error(t, (<-replies).err)

			require.Eventually(t, func() bool { return len(publisher.Completed()) == 1 }, time.Second, time.Millisecond)

			completed := publisher.Completed()
			assert.True(t, completed[0].Data.Cancelled)
			assert.Equal(t, testCase.expected, completed[0].Err)
		})
	}
}

func TestFailedReloadDoesNotInterruptRequests(t *testing.T) {
	ports := testutils.GetFreePorts(t, 2)
	instance := newInstance(t)
	slow := newBlocking()

	current := newStub([]server.Target{target(ports[0], slow)})
	require.NoError(t, instance.Apply(t.Context(), current, events.ServerStarted{}))

	replies := postUnread(t, ports[0])

	<-slow.entered

	occupy(t, ports[1])

	next := newStub([]server.Target{target(ports[0], respond("next")), target(ports[1], respond("next"))})
	require.Error(t, instance.Apply(t.Context(), next, events.ServerRestarted{}))

	close(slow.release)
	assert.Equal(t, reply{body: "slow"}, <-replies)
	assert.False(t, isClosed(current.closed))
}

func TestReloadKeepsIdleConnectionsUsable(t *testing.T) {
	port := testutils.GetFreePort(t)
	instance := newInstance(t)
	client := newClient()
	url := hosts.Loopback.HTTPPort(port).String()

	remote := infra.HandlerFunc(func(writer contracts.ResponseWriter, request *contracts.Request) error {
		err := request.Context().Err()
		if err != nil {
			return err
		}

		_, err = io.WriteString(writer, request.RemoteAddr)

		return err
	})

	require.NoError(t, instance.Apply(t.Context(), newStub([]server.Target{target(port, remote)}), events.ServerStarted{}))

	before, err := get(t, client, url)
	require.NoError(t, err)

	for range 3 {
		next := newStub([]server.Target{target(port, remote)})
		require.NoError(t, instance.Apply(t.Context(), next, events.ServerRestarted{}))

		after, err := get(t, client, url)
		require.NoError(t, err)
		assert.Equal(t, before, after)
	}
}
