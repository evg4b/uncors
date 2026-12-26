package engine

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/evg4b/uncors/internal/certs"
	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/engine/generation"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/internal/server"
	"github.com/evg4b/uncors/internal/telemetry"
	"github.com/spf13/afero"
)

type Engine struct {
	fs        afero.Fs
	publisher events.Publisher
	version   string
	certs     *certs.Manager
	server    *server.Server
	resources *generation.Resources

	// Serializes Start, Restart, Shutdown and Close for their whole duration:
	// guarding only the generation swap lets overlapping restarts orphan listeners.
	mu         sync.Mutex
	generation *generation.Generation
	tlsHosts   []string
	retiring   sync.WaitGroup
}

func New(options ...Option) *Engine {
	engine := helpers.ApplyOptions(&Engine{
		publisher: events.NoopPublisher{},
		resources: generation.NewResources(),
	}, options)

	return engine
}

func (e *Engine) Start(ctx context.Context, uncorsConfig *config.UncorsConfig) error {
	start := func(ctx context.Context, targets []server.Target) (<-chan struct{}, error) {
		return nil, e.server.Start(ctx, targets)
	}

	return e.apply(ctx, "engine.start", uncorsConfig, start, events.ServerStarted{Mappings: uncorsConfig.Mappings})
}

func (e *Engine) Restart(ctx context.Context, uncorsConfig *config.UncorsConfig) error {
	served := events.ServerRestarted{Mappings: uncorsConfig.Mappings}

	return e.apply(ctx, "engine.restart", uncorsConfig, e.server.Restart, served)
}

func (e *Engine) Shutdown(ctx context.Context) error {
	return e.stop(ctx, "engine.shutdown", e.server.Shutdown)
}

func (e *Engine) Close() error {
	return e.stop(context.Background(), "engine.close", func(context.Context) error {
		return e.server.Close()
	})
}

func (e *Engine) Wait() {
	e.server.Wait()
	e.retiring.Wait()
}

// When serve fails the new generation is released and the current one is
// kept: server.Restart relies on it to serve the previous targets again.
func (e *Engine) apply(
	ctx context.Context,
	span string,
	uncorsConfig *config.UncorsConfig,
	serve func(context.Context, []server.Target) (<-chan struct{}, error),
	served events.Event,
) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	err := ctx.Err()
	if err != nil {
		return err
	}

	return telemetry.Run(ctx, span, func(ctx context.Context) error {
		next, err := generation.NewGeneration(
			generation.WithFs(e.fs),
			generation.WithPublisher(e.publisher),
			generation.WithVersion(e.version),
			generation.WithResources(e.resources),
			generation.WithUncorsConfig(uncorsConfig),
		)
		if err != nil {
			return err
		}

		tlsHosts := httpsHosts(uncorsConfig.Mappings)
		e.certs.SetHosts(slices.Concat(e.tlsHosts, tlsHosts))

		retired, err := serve(ctx, next.Targets())
		if err != nil {
			e.certs.SetHosts(e.tlsHosts)

			return errors.Join(err, next.Discard())
		}

		previous := e.swap(next)

		e.tlsHosts = tlsHosts
		e.certs.SetHosts(tlsHosts)
		e.publisher.Publish(served)

		if retired == nil {
			return closeGeneration(ctx, previous)
		}

		e.retire(ctx, previous, retired)

		return nil
	})
}

func (e *Engine) retire(ctx context.Context, previous *generation.Generation, retired <-chan struct{}) {
	ctx = context.WithoutCancel(ctx)

	e.retiring.Go(func() {
		<-retired

		err := closeGeneration(ctx, previous)
		if err != nil {
			telemetry.Error(ctx, "failed to release the previous configuration", telemetry.Err(err))
			e.publisher.Publish(events.Notice{
				Level: events.NoticeError,
				Text:  "Failed to release the previous configuration: " + err.Error(),
			})
		}
	})
}

func (e *Engine) stop(ctx context.Context, span string, release func(context.Context) error) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	return telemetry.Run(ctx, span, func(ctx context.Context) error {
		err := release(ctx)

		e.retiring.Wait()

		return errors.Join(err, closeGeneration(ctx, e.swap(nil)))
	})
}

func (e *Engine) swap(next *generation.Generation) *generation.Generation {
	previous := e.generation
	e.generation = next

	return previous
}

func httpsHosts(mappings config.Mappings) []string {
	hosts := make([]string, 0, len(mappings))

	for _, mapping := range mappings {
		if mapping.From.Scheme == "https" {
			hosts = append(hosts, mapping.From.Hostname)
		}
	}

	return hosts
}

func closeGeneration(ctx context.Context, instance *generation.Generation) error {
	if instance == nil {
		return nil
	}

	return telemetry.Run(ctx, "generation.close", func(context.Context) error {
		return instance.Close()
	})
}
