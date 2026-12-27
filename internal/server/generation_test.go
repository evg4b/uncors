package server_test

import "github.com/evg4b/uncors/internal/server"

type stubGeneration struct {
	targets   []server.Target
	closed    chan struct{}
	discarded chan struct{}
	closeErr  error
}

func newStub(targets []server.Target) *stubGeneration {
	return &stubGeneration{
		targets:   targets,
		closed:    make(chan struct{}),
		discarded: make(chan struct{}),
	}
}

func (g *stubGeneration) Targets() []server.Target {
	return g.targets
}

func (g *stubGeneration) Close() error {
	close(g.closed)

	return g.closeErr
}

func (g *stubGeneration) Discard() error {
	close(g.discarded)

	return nil
}
