package supervisor

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/frontends"
	"github.com/evg4b/uncors/internal/generation"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/server"
	"github.com/evg4b/uncors/internal/version"
	"github.com/spf13/afero"
)

const (
	versionCheckDelay = 50 * time.Millisecond
	frontendBuffer    = 1000
	commandsBuffer    = 8
)

func defaultSupervisor() Supervisor {
	return Supervisor{
		resources: generation.NewResources(),
		commands:  make(chan events.Command, commandsBuffer),
		reloads:   make(chan struct{}, 1),
	}
}

//go:generate go tool options-gen -from-struct=Supervisor -exclude=^(Commands|Reloads|Resources) -defaults-from=func=defaultSupervisor
type Supervisor struct {
	interactive   bool
	bus           *events.Bus
	server        *server.Server
	configManager *config.Manager
	fs            afero.Fs
	stdout        io.Writer

	commands  chan events.Command
	reloads   chan struct{}
	resources *generation.Resources
}

func (s *Supervisor) Supervise(ctx context.Context, frontend frontends.Frontend) error {
	uncorsConfig, err := s.configManager.Load()
	if err != nil {
		return err
	}

	bus := events.NewBus()

	subscription := bus.Subscribe(frontendBuffer)
	frontendDone := make(chan error, 1)

	go func() {
		frontendDone <- frontend(subscription, s.commands)
	}()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	s.watchConfig(ctx)

	initial, err := generation.NewGeneration(
		generation.WithFs(s.fs),
		generation.WithPublisher(bus),
		generation.WithResources(s.resources),
		generation.WithUncorsConfig(uncorsConfig),
	)
	if err == nil {
		err = s.server.Apply(ctx, initial, events.ServerStarted{Mappings: uncorsConfig.Mappings})
	}

	if err != nil {
		bus.Close()

		return errors.Join(err, <-frontendDone, s.server.Close())
	}

	go s.checkVersion(ctx, uncorsConfig.Proxy)

	frontendExited, frontendErr := s.run(ctx, frontendDone)

	s.shutdown(ctx)
	s.announceStopped()

	if !frontendExited {
		frontendErr = <-frontendDone
	}

	return frontendErr
}

func (s *Supervisor) run(ctx context.Context, frontendDone <-chan error) (bool, error) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)

	defer signal.Stop(signals)

	reloadCtx, cancelReload := context.WithCancel(ctx)
	defer cancelReload()

	reloads := &reloader{
		reload: s.reload,
		done:   make(chan struct{}, 1),
	}

	for {
		select {
		case <-ctx.Done():
			return false, nil
		case sig := <-signals:
			s.onSignal(sig)

			return false, nil
		case err := <-frontendDone:
			return true, err
		case <-s.reloads:
			reloads.request(reloadCtx)
		case <-reloads.done:
			reloads.finished(reloadCtx)
		case command := <-s.commands:
			if s.handle(reloadCtx, command, reloads) {
				return false, nil
			}
		}
	}
}

func (s *Supervisor) handle(ctx context.Context, command events.Command, reloads *reloader) bool {
	switch command.(type) {
	case events.Restart:
		reloads.request(ctx)
	case events.Shutdown:
		return true
	}

	return false
}

type reloader struct {
	reload  func(context.Context)
	done    chan struct{}
	running bool
	pending bool
}

func (r *reloader) request(ctx context.Context) {
	if r.running {
		r.pending = true

		return
	}

	r.running = true

	go func() {
		r.reload(ctx)

		r.done <- struct{}{}
	}()
}

func (r *reloader) finished(ctx context.Context) {
	r.running = false

	if r.pending {
		r.pending = false
		r.request(ctx)
	}
}

func (s *Supervisor) onSignal(sig os.Signal) {
	if sig == syscall.SIGINT && !s.interactive {
		// Move past the "^C" the terminal echoed.
		_, _ = io.WriteString(s.stdout, "\n")
	}
}

func (s *Supervisor) reload(ctx context.Context) {
	uncorsConfig, err := s.configManager.Load()
	if err == nil {
		var next *generation.Generation

		next, err = generation.NewGeneration(
			generation.WithFs(s.fs),
			generation.WithPublisher(s.bus),
			generation.WithResources(s.resources),
			generation.WithUncorsConfig(uncorsConfig),
		)
		if err == nil {
			err = s.server.Apply(ctx, next, events.ServerRestarted{Mappings: uncorsConfig.Mappings})
		}
	}

	if err != nil && ctx.Err() == nil {
		s.bus.Publish(events.ReloadFailed{Err: err})
	}
}

// Uses a fresh context: ctx may be the one that ended the run.
func (s *Supervisor) shutdown(ctx context.Context) {
	_ = s.server.Shutdown(context.WithoutCancel(ctx))
	s.server.Wait()
}

func (s *Supervisor) announceStopped() {
	s.bus.Publish(events.ServerStopped{})
	s.bus.Close()
}

func (s *Supervisor) watchConfig(ctx context.Context) {
	err := s.configManager.Watch(ctx, func() {
		select {
		case s.reloads <- struct{}{}:
		default:
		}
	}, func(err error) {
		s.bus.Publish(events.Notice{
			Level: events.NoticeError,
			Text:  "Config watcher error: " + err.Error(),
		})
	})
	if err != nil {
		s.bus.Publish(events.Notice{
			Level: events.NoticeError,
			Text:  "Failed to watch config file: " + err.Error(),
		})

		return
	}
}

func (s *Supervisor) checkVersion(ctx context.Context, proxyURL string) {
	select {
	case <-time.After(versionCheckDelay):
	case <-ctx.Done():
		return
	}

	client, err := infra.MakeHTTPClient(proxyURL)
	if err != nil {
		return
	}

	defer client.CloseIdleConnections()

	checker := version.NewVersionChecker(
		version.WithHTTPClient(client),
		version.WithCurrentVersion(version.Version),
	)

	latest, available := checker.CheckNewVersion(ctx)
	if available {
		s.bus.Publish(events.NewVersionAvailable{
			Current: checker.Current(),
			Latest:  latest,
		})
	}
}
