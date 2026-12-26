package engine

import (
	"github.com/evg4b/uncors/internal/certs"
	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/server"
	"github.com/spf13/afero"
)

func (g *Generation) CacheStore() contracts.Cache {
	return g.cacheStore
}

// NewForTest wires the cert manager and server the way the supervisor does.
func NewForTest(fs afero.Fs, publisher events.Publisher) *Engine {
	manager := certs.NewManager(fs, publisher)

	return New(
		WithFs(fs),
		WithPublisher(publisher),
		WithCertManager(manager),
		WithServer(server.New(manager.GetCertificate, publisher)),
	)
}
