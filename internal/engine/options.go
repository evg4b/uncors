package engine

import (
	"github.com/evg4b/uncors/internal/contracts"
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

func WithCertManager(manager contracts.CertsManager) Option {
	return func(e *Engine) {
		e.certs = manager
	}
}

func WithServer(serv *server.Server) Option {
	return func(e *Engine) {
		e.server = serv
	}
}

func WithFs(fs afero.Fs) Option {
	return func(e *Engine) {
		e.fs = fs
	}
}
