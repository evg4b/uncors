package frontends_test

import (
	"bytes"
	"syscall"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/frontends"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHeadlessRun(t *testing.T) {
	t.Run("renders events until the bus closes", func(t *testing.T) {
		output := &bytes.Buffer{}
		bus := events.NewBus()
		subscription := bus.Subscribe(1)

		bus.Publish(events.ServerStopped{})
		bus.Close()

		require.NoError(t, frontends.Headless(output).Run(subscription, nil))
		assert.Contains(t, ansi.Strip(output.String()), "Server was stopped")
	})

	t.Run("reports dropped events", func(t *testing.T) {
		output := &bytes.Buffer{}
		bus := events.NewBus()
		subscription := bus.Subscribe(1)

		bus.Publish(events.RequestCompleted{})
		bus.Close()

		require.NoError(t, frontends.Headless(output).Run(subscription, nil))
		assert.Contains(t, ansi.Strip(output.String()), "1 events were dropped")
	})
}

func TestHeadlessOnSignal(t *testing.T) {
	t.Run("moves past the echoed ^C", func(t *testing.T) {
		output := &bytes.Buffer{}
		frontends.Headless(output).OnSignal(syscall.SIGINT)

		assert.Equal(t, "\n", output.String())
	})

	t.Run("writes nothing for other signals", func(t *testing.T) {
		output := &bytes.Buffer{}
		frontends.Headless(output).OnSignal(syscall.SIGTERM)

		assert.Empty(t, output.String())
	})
}
