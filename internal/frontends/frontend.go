package frontends

import (
	"os"

	"github.com/evg4b/uncors/internal/events"
)

type Frontend interface {
	Run(subscription *events.Subscription, commands chan<- events.Command) error
	OnSignal(sig os.Signal)
}
