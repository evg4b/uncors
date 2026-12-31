package frontends

import (
	tea "charm.land/bubbletea/v2"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/tui"
)

func Interactive() Frontend {
	return func(subscription *events.Subscription, commands chan<- events.Command) error {
		app := tui.NewUncorsApp(subscription, commands)

		_, err := tea.NewProgram(app).Run()

		return err
	}
}
