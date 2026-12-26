package engine

import (
	"github.com/evg4b/uncors/internal/certs"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/server"
	"github.com/spf13/afero"
)

type Option = func(*Engine)

func WithPublisher(publisher events.Publisher) Option {
	return func(e *Engine) {
		e.publisher = publisher
	}
}

func WithVersion(version string) Option {
	return func(e *Engine) {
		e.version = version
	}
}

func WithCertManager(manager *certs.Manager) Option {
	return func(e *Engine) {
		e.certs = manager
	}
}

func WithServer(server *server.Server) Option {
	return func(e *Engine) {
		e.server = server
	}
}

func WithFs(fs afero.Fs) Option {
	return func(e *Engine) {
		e.fs = fs
	}
}
