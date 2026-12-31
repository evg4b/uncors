package frontends

import (
	"io"

	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/tui/render"
)

type Frontend func(subscription *events.Subscription, commands chan<- events.Command) error

func Headless(stdout io.Writer) Frontend {
	return func(subscription *events.Subscription, commands chan<- events.Command) error {
		output := render.NewCliOutput(stdout)
		renderer := render.NewEventRenderer(output)

		for event := range subscription.Events() {
			renderer.Render(event)
		}

		if dropped := subscription.Dropped(); dropped > 0 {
			output.Warnf("%d events were dropped to keep the proxy responsive", dropped)
		}

		return nil
	}
}
