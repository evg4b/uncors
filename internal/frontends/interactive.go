package frontends

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/tui"
)

type InteractiveForntend struct{}

func Interactive() Frontend {
	return &InteractiveForntend{}
}

func (f *InteractiveForntend) Run(subscription *events.Subscription, commands chan<- events.Command) error {
	app := tui.NewUncorsApp(subscription, commands)

	_, err := tea.NewProgram(app).Run()
	if err != nil {
		return fmt.Errorf("failed to run the TUI: %w", err)
	}

	return nil
}

func (f *InteractiveForntend) OnSignal(os.Signal) {
	// Bubble Tea restores the terminal itself.
}
