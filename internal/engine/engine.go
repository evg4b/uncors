package engine

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/contracts"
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
	certs     contracts.CertsManager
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
	return helpers.ApplyOptions(
		&Engine{
			publisher: events.NoopPublisher{},
			resources: generation.NewResources(),
		},
		options,
	)
}

func (e *Engine) Start(rawCtx context.Context, uncorsConfig *config.UncorsConfig) error {
	return e.safe(rawCtx, func(ctx context.Context) error {
		next, err := e.nextGeneration(uncorsConfig)
		if err != nil {
			return err
		}

		tlsHosts := httpsHosts(uncorsConfig.Mappings)
		e.certs.SetHosts(slices.Concat(e.tlsHosts, tlsHosts))

		err = e.server.Start(ctx, next.Targets())
		if err != nil {
			e.certs.SetHosts(e.tlsHosts)

			return errors.Join(err, next.Discard())
		}

		previous := e.swap(next)

		e.tlsHosts = tlsHosts
		e.certs.SetHosts(tlsHosts)
		e.publisher.Publish(events.ServerStarted{
			Mappings: uncorsConfig.Mappings,
		})

		return closeGeneration(ctx, previous)
	})
}

// Restart releases the new generation and keeps the current one when the server
// fails: server.Restart relies on it to serve the previous targets again.
func (e *Engine) Restart(rawCtx context.Context, uncorsConfig *config.UncorsConfig) error {
	return e.safe(rawCtx, func(ctx context.Context) error {
		next, err := e.nextGeneration(uncorsConfig)
		if err != nil {
			return err
		}

		tlsHosts := httpsHosts(uncorsConfig.Mappings)
		e.certs.SetHosts(slices.Concat(e.tlsHosts, tlsHosts))

		retired, err := e.server.Restart(ctx, next.Targets())
		if err != nil {
			e.certs.SetHosts(e.tlsHosts)

			return errors.Join(err, next.Discard())
		}

		previous := e.swap(next)

		e.tlsHosts = tlsHosts
		e.certs.SetHosts(tlsHosts)
		e.publisher.Publish(events.ServerRestarted{
			Mappings: uncorsConfig.Mappings,
		})

		e.retire(ctx, previous, retired)

		return nil
	})
}

func (e *Engine) Shutdown(ctx context.Context) error {
	ctx, span := telemetry.Start(ctx, "engine.shutdown")
	defer span.End()

	return e.safe(ctx, func(ctx context.Context) error {
		err := e.server.Shutdown(ctx)

		e.retiring.Wait()

		err = errors.Join(err, closeGeneration(ctx, e.swap(nil)))
		telemetry.Fail(span, err)

		return err
	})
}

func (e *Engine) Close() error {
	ctx, span := telemetry.Start(context.Background(), "engine.close")
	defer span.End()

	return e.safe(ctx, func(ctx context.Context) error {
		err := e.server.Close()

		e.retiring.Wait()

		err = errors.Join(err, closeGeneration(ctx, e.swap(nil)))
		telemetry.Fail(span, err)

		return err
	})
}

func (e *Engine) Wait() {
	e.server.Wait()
	e.retiring.Wait()
}

func (e *Engine) safe(ctx context.Context, action func(ctx context.Context) error) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	err := ctx.Err()
	if err != nil {
		return err
	}

	return action(ctx)
}

func (e *Engine) nextGeneration(uncorsConfig *config.UncorsConfig) (*generation.Generation, error) {
	return generation.NewGeneration(
		generation.WithFs(e.fs),
		generation.WithPublisher(e.publisher),
		generation.WithVersion(e.version),
		generation.WithResources(e.resources),
		generation.WithUncorsConfig(uncorsConfig),
	)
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
	_, span := telemetry.Start(ctx, "generation.close")
	defer span.End()

	if instance == nil {
		return nil
	}

	err := instance.Close()
	if err != nil {
		telemetry.Fail(span, err)

		return err
	}

	return nil
}
