package frontends

import (
	"io"
	"os"
	"syscall"

	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/tui/render"
)

type HeadlessForntend struct {
	stdout io.Writer
}

func (f *HeadlessForntend) Run(subscription *events.Subscription, commands chan<- events.Command) error {
	output := render.NewCliOutput(f.stdout)
	renderer := render.NewEventRenderer(output)

	for event := range subscription.Events() {
		renderer.Render(event)
	}

	if dropped := subscription.Dropped(); dropped > 0 {
		output.Warnf("%d events were dropped to keep the proxy responsive", dropped)
	}

	return nil
}

func (f *HeadlessForntend) OnSignal(sig os.Signal) {
	if sig == syscall.SIGINT {
		// Move past the "^C" the terminal echoed.
		_, _ = io.WriteString(f.stdout, "\n")
	}
}

func Headless(stdout io.Writer) Frontend {
	return &HeadlessForntend{stdout: stdout}
}
