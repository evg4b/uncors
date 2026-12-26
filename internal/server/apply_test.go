package server_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/server"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/evg4b/uncors/testing/mocks"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errRelease = errors.New("release failed")

func isClosed(channel <-chan struct{}) bool {
	select {
	case <-channel:
		return true
	default:
		return false
	}
}

func TestApplyClosesTheReplacedGeneration(t *testing.T) {
	t.Run("only after its last handler returns", func(t *testing.T) {
		port := testutils.GetFreePort(t)
		instance := newInstance(t)
		slow := newBlocking()
		slow.stubborn = true

		server.SetShutdownTimeout(instance, time.Minute)

		first := newStub([]server.Target{target(port, slow)})
		require.NoError(t, instance.Apply(t.Context(), first, events.ServerStarted{}))

		go func() {
			_, _ = get(t, newClient(), hosts.Loopback.HTTPPort(port).String())
		}()

		<-slow.entered

		second := newStub([]server.Target{target(port, respond("second"))})
		require.NoError(t, instance.Apply(t.Context(), second, events.ServerRestarted{}))

		assert.Never(t, func() bool { return isClosed(first.closed) }, 100*time.Millisecond, 10*time.Millisecond)

		close(slow.release)
		testutils.WaitClosed(t, first.closed)

		assert.False(t, isClosed(first.discarded))
		assert.False(t, isClosed(second.closed))
	})

	t.Run("and reports a failure to close it", func(t *testing.T) {
		ports := testutils.GetFreePorts(t, 2)
		publisher := &testutils.EventRecorder{}
		instance := server.New(mocks.NewCertsManagerMock(t).SetHostsMock.Return(), publisher)

		first := newStub([]server.Target{target(ports[0], respond("first"))})
		first.closeErr = errRelease
		require.NoError(t, instance.Apply(t.Context(), first, events.ServerStarted{}))

		second := newStub([]server.Target{target(ports[1], respond("second"))})
		require.NoError(t, instance.Apply(t.Context(), second, events.ServerRestarted{}))
		require.NoError(t, instance.Close())

		assert.Equal(t, []events.Notice{{
			Level: events.NoticeError,
			Text:  "Failed to release the previous configuration: release failed",
		}}, publisher.Notices())
	})
}

func TestApplyDiscardsAGenerationItCannotServe(t *testing.T) {
	t.Run("when a port is taken", func(t *testing.T) {
		ports := testutils.GetFreePorts(t, 2)
		bus := events.NewBus()
		subscription := bus.Subscribe(10)
		instance := server.New(mocks.NewCertsManagerMock(t).SetHostsMock.Return(), bus)

		first := newStub([]server.Target{target(ports[0], respond("first"))})
		require.NoError(t, instance.Apply(t.Context(), first, events.ServerStarted{}))
		require.Equal(t, events.ServerStarted{}, <-subscription.Events())

		defer testutils.Close(t, instance)

		occupy(t, ports[1])

		second := newStub([]server.Target{target(ports[1], respond("second"))})
		require.Error(t, instance.Apply(t.Context(), second, events.ServerRestarted{}))

		assert.True(t, isClosed(second.discarded))
		assert.False(t, isClosed(second.closed))
		assert.False(t, isClosed(first.closed))

		select {
		case event := <-subscription.Events():
			assert.Failf(t, "unexpected event", "a failed restart published %#v", event)
		default:
		}
	})

	t.Run("when the context is cancelled", func(t *testing.T) {
		ports := testutils.GetFreePorts(t, 2)
		instance := newInstance(t)

		first := newStub([]server.Target{target(ports[0], respond("first"))})
		require.NoError(t, instance.Apply(t.Context(), first, events.ServerStarted{}))

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		moved := newStub([]server.Target{target(ports[1], respond("moved"))})
		require.ErrorIs(t, instance.Apply(ctx, moved, events.ServerRestarted{}), context.Canceled)

		kept := newStub([]server.Target{target(ports[0], respond("kept"))})
		require.ErrorIs(t, instance.Apply(ctx, kept, events.ServerRestarted{}), context.Canceled)

		assert.True(t, isClosed(moved.discarded))
		assert.True(t, isClosed(kept.discarded))
		assert.True(t, testutils.IsPortFree(ports[1]))

		body, err := get(t, newClient(), hosts.Loopback.HTTPPort(ports[0]).String())
		require.NoError(t, err)
		assert.Equal(t, "first", body)
	})
}

func TestConcurrentAppliesLeaveOneGenerationServing(t *testing.T) {
	const restarts = 8

	ports := testutils.GetFreePorts(t, restarts)
	instance := newInstance(t)
	generations := make([]*stubGeneration, restarts)

	var waitGroup sync.WaitGroup

	for index, port := range ports {
		generations[index] = newStub([]server.Target{target(port, respond("ok"))})

		waitGroup.Go(func() {
			assert.NoError(t, instance.Apply(t.Context(), generations[index], events.ServerRestarted{}))
		})
	}

	waitGroup.Wait()

	open := func() int {
		count := 0

		for _, generation := range generations {
			if !isClosed(generation.closed) {
				count++
			}
		}

		return count
	}

	require.Eventually(t, func() bool { return open() == 1 }, time.Second, 10*time.Millisecond)

	for index, port := range ports {
		assert.Equal(t, isClosed(generations[index].closed), testutils.IsPortFree(port))
	}
}

func TestShutdownReleasesEverything(t *testing.T) {
	t.Run("and is idempotent", func(t *testing.T) {
		port := testutils.GetFreePort(t)
		instance := server.New(mocks.NewCertsManagerMock(t).SetHostsMock.Return(), events.NoopPublisher{})
		current := newStub([]server.Target{target(port, respond("ok"))})
		require.NoError(t, instance.Apply(t.Context(), current, events.ServerStarted{}))

		require.NoError(t, instance.Shutdown(t.Context()))
		assert.True(t, isClosed(current.closed))
		assert.True(t, testutils.IsPortFree(port))

		require.NoError(t, instance.Shutdown(t.Context()))
		require.NoError(t, instance.Close())
	})

	t.Run("even when its context is cancelled", func(t *testing.T) {
		port := testutils.GetFreePort(t)
		instance := newInstance(t)
		current := newStub([]server.Target{target(port, respond("ok"))})
		require.NoError(t, instance.Apply(t.Context(), current, events.ServerStarted{}))

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_ = instance.Shutdown(ctx)

		assert.True(t, isClosed(current.closed))
		assert.True(t, testutils.IsPortFree(port))
	})
}

func TestApplyUpdatesTheHostsWithCertificates(t *testing.T) {
	ports := testutils.GetFreePorts(t, 2)
	secure := func(names ...string) server.Target {
		secured := target(ports[0], respond("ok"))
		secured.EnableTLS = true
		secured.TLSHosts = names

		return secured
	}

	var calls [][]string

	manager := mocks.NewCertsManagerMock(t).SetHostsMock.Set(func(names []string) {
		calls = append(calls, names)
	})
	instance := server.New(manager, events.NoopPublisher{})

	defer testutils.Close(t, instance)

	apply := func(targets ...server.Target) error {
		calls = nil

		return instance.Apply(t.Context(), newStub(targets), events.ServerRestarted{})
	}

	require.NoError(t, apply(secure("one")))
	assert.Equal(t, [][]string{{"one"}, {"one"}}, calls)

	require.NoError(t, apply(secure("two")))
	assert.Equal(t, [][]string{{"one", "two"}, {"two"}}, calls, "both hosts are served while the server switches")

	occupy(t, ports[1])

	require.Error(t, apply(secure("three"), target(ports[1], respond("ok"))))
	assert.Equal(t, [][]string{{"two", "three"}, {"two"}}, calls, "a failure restores the hosts")
}
