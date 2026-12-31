package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/evg4b/uncors/internal/certs"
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

type supervisor struct {
	// env           Env
	interactive   bool
	bus           *events.Bus
	server        *server.Server
	resources     *generation.Resources
	configManager *config.Manager
	commands      chan events.Command
	reloads       chan struct{}
	fs            afero.Fs
	stdout        io.Writer
}

func Supervise(
	ctx context.Context,
	fs afero.Fs,
	stdout io.Writer,
	configManager *config.Manager,
	frontend frontends.Frontend,
	isInteractive bool,
) error {
	uncorsConfig, err := configManager.Load()
	if err != nil {
		return err
	}

	bus := events.NewBus()
	supervisor := &supervisor{
		fs:            fs,
		stdout:        stdout,
		configManager: configManager,
		interactive:   isInteractive,
		bus:           bus,
		server:        server.New(certs.NewManager(fs, bus), bus),
		resources:     generation.NewResources(),
		commands:      make(chan events.Command, commandsBuffer),
		// One pending reload is enough: it reads the file as it is then.
		reloads: make(chan struct{}, 1),
	}

	subscription := bus.Subscribe(frontendBuffer)
	frontendDone := make(chan error, 1)

	go func() {
		frontendDone <- frontend(subscription, supervisor.commands)
	}()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	supervisor.watchConfig(ctx)

	initial, err := generation.NewGeneration(
		generation.WithFs(fs),
		generation.WithPublisher(bus),
		generation.WithResources(supervisor.resources),
		generation.WithUncorsConfig(uncorsConfig),
	)
	if err == nil {
		err = supervisor.server.Apply(ctx, initial, events.ServerStarted{Mappings: uncorsConfig.Mappings})
	}

	if err != nil {
		bus.Close()

		return errors.Join(err, <-frontendDone, supervisor.server.Close())
	}

	go supervisor.checkVersion(ctx, uncorsConfig.Proxy)

	frontendExited, frontendErr := supervisor.run(ctx, frontendDone)

	supervisor.shutdown(ctx)
	supervisor.announceStopped()

	if !frontendExited {
		frontendErr = <-frontendDone
	}

	return frontendErr
}

func (s *supervisor) run(ctx context.Context, frontendDone <-chan error) (bool, error) {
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

func (s *supervisor) handle(ctx context.Context, command events.Command, reloads *reloader) bool {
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

func (s *supervisor) onSignal(sig os.Signal) {
	if sig == syscall.SIGINT && !s.interactive {
		// Move past the "^C" the terminal echoed.
		_, _ = io.WriteString(s.stdout, "\n")
	}
}

func (s *supervisor) reload(ctx context.Context) {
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
func (s *supervisor) shutdown(ctx context.Context) {
	_ = s.server.Shutdown(context.WithoutCancel(ctx))
	s.server.Wait()
}

func (s *supervisor) announceStopped() {
	s.bus.Publish(events.ServerStopped{})
	s.bus.Close()
}

func (s *supervisor) watchConfig(ctx context.Context) {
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

func (s *supervisor) checkVersion(ctx context.Context, proxyURL string) {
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
