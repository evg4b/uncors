package generation

import (
	"net/http"

	"github.com/evg4b/uncors/internal/engine/shared"
	"github.com/evg4b/uncors/internal/handler/cache"
	"github.com/evg4b/uncors/internal/urlreplacer"
	harlib "github.com/evg4b/uncors/pkg/har"
)

// Resources outlive a single generation: a reload takes over the ones whose
// key did not change instead of building them again.
type Resources struct {
	clients   *shared.Shared[*http.Client]
	caches    *shared.Shared[*cache.RistrettoCache]
	harFiles  *shared.Shared[*harlib.Writer]
	replacers *shared.Shared[*urlreplacer.Replacers]
}

func NewResources() *Resources {
	return &Resources{
		clients: shared.New(func(client *http.Client, _ bool) error {
			client.CloseIdleConnections()

			return nil
		}),
		caches: shared.New(func(store *cache.RistrettoCache, _ bool) error {
			return store.Close()
		}),
		harFiles: shared.New(func(writer *harlib.Writer, discard bool) error {
			if discard {
				return writer.Discard()
			}

			return writer.Close()
		}),
		replacers: shared.New(func(*urlreplacer.Replacers, bool) error {
			return nil
		}),
	}
}
