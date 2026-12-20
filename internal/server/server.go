package server

import (
	"context"
	"crypto/tls"
	"errors"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

const shutdownTimeout = 15 * time.Second

type Target struct {
	Address   string
	Handler   http.Handler
	EnableTLS bool
}

type listenerKey struct {
	address string
	tls     bool
}

func (t Target) key() listenerKey {
	return listenerKey{
		address: t.Address,
		tls:     t.EnableTLS,
	}
}

type Server struct {
	wg sync.WaitGroup

	mu        sync.Mutex
	listeners map[listenerKey]*portListener
	requests  *requests
	stopped   chan struct{}

	tlsConfig       *tls.Config
	pipeline        pipeline
	shutdownTimeout time.Duration
}

func New(getCertificate func(*tls.ClientHelloInfo) (*tls.Certificate, error), publisher events.Publisher) *Server {
	return &Server{
		listeners: map[listenerKey]*portListener{},
		requests:  newRequests(),
		stopped:   make(chan struct{}),
		tlsConfig: &tls.Config{
			MinVersion:     tls.VersionTLS12,
			GetCertificate: getCertificate,
		},
		pipeline:        pipeline{publisher: publisher},
		shutdownTimeout: shutdownTimeout,
	}
}

func (s *Server) Start(ctx context.Context, targets []Target) error {
	return telemetry.Run(ctx, "server.start", func(ctx context.Context) error {
		_, err := s.apply(ctx, targets)

		return err
	})
}

// Restart cuts off the requests of the previous targets. The returned channel
// is closed once their handlers return.
func (s *Server) Restart(ctx context.Context, targets []Target) (<-chan struct{}, error) {
	s.wg.Add(1)
	defer s.wg.Done()

	var retired <-chan struct{}

	err := telemetry.Run(ctx, "server.restart", func(ctx context.Context) error {
		var err error

		retired, err = s.apply(ctx, targets)

		return err
	})

	return retired, err
}

func (s *Server) Shutdown(ctx context.Context) error {
	return telemetry.Run(ctx, "server.shutdown", func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, s.shutdownTimeout)
		defer cancel()

		listeners, current := s.release()
		idle, err := current.stop()
		errs := make([]error, len(listeners))

		var waitGroup sync.WaitGroup
		for index, portListener := range listeners {
			waitGroup.Go(func() {
				errs[index] = portListener.Shutdown(ctx)
			})
		}

		waitGroup.Wait()

		select {
		case <-idle:
		case <-ctx.Done():
			err = errors.Join(err, ctx.Err())
		}

		return errors.Join(err, errors.Join(errs...))
	})
}

func (s *Server) Close() error {
	listeners, current := s.release()

	var errs []error

	for _, portListener := range listeners {
		errs = append(errs, portListener.Close())
	}

	_, err := current.stop()

	return errors.Join(append(errs, err)...)
}

func (s *Server) Wait() {
	s.wg.Wait()
}

// Every target is bound before any is served, so a start that fails leaves
// nothing listening.
func (s *Server) apply(ctx context.Context, targets []Target) (<-chan struct{}, error) {
	trace.SpanFromContext(ctx).SetAttributes(attribute.Int("uncors.listeners", len(targets)))

	s.mu.Lock()
	defer s.mu.Unlock()

	held := make(map[string]*portListener, len(s.listeners))
	for _, portListener := range s.listeners {
		held[portListener.target.Address] = portListener
	}

	fresh := make(map[listenerKey]*portListener, len(targets))

	var (
		switched []Target
		errs     []error
	)

	for _, target := range targets {
		if _, ok := s.listeners[target.key()]; ok {
			continue
		}

		if _, ok := held[target.Address]; ok {
			switched = append(switched, target)

			continue
		}

		errs = append(errs, s.listen(ctx, target, fresh))
	}

	err := errors.Join(errs...)
	if err != nil {
		closeListeners(fresh)

		return nil, err
	}

	// An address that switches between http and https is freed before it
	// is bound again; if that fails, the previous listeners come back.
	released := make(map[listenerKey]*portListener, len(switched))

	for _, target := range switched {
		previous := held[target.Address]
		released[previous.target.key()] = previous
		s.drop(previous)

		err = s.listen(ctx, target, fresh)
		if err != nil {
			closeListeners(fresh)

			return nil, errors.Join(err, s.restore(ctx, released))
		}
	}

	return s.swap(ctx, targets, fresh), nil
}

func (s *Server) listen(ctx context.Context, target Target, into map[listenerKey]*portListener) error {
	portListener, err := listen(ctx, target, s.tlsConfig, s.pipeline.handle)
	if err != nil {
		return err
	}

	into[target.key()] = portListener

	return nil
}

func (s *Server) swap(ctx context.Context, targets []Target, fresh map[listenerKey]*portListener) <-chan struct{} {
	current := newRequests()
	wanted := make(map[listenerKey]bool, len(targets))

	for _, target := range targets {
		wanted[target.key()] = true

		portListener, ok := fresh[target.key()]
		if !ok {
			portListener = s.listeners[target.key()]
		}

		portListener.route.Store(&route{
			handler:  target.Handler,
			requests: current,
		})
	}

	for key, portListener := range s.listeners {
		if !wanted[key] {
			s.drop(portListener)
		}
	}

	for key, portListener := range fresh {
		s.listeners[key] = portListener
		portListener.serve(&s.wg)
	}

	previous := s.requests
	s.requests = current

	return s.retire(ctx, previous)
}

func (s *Server) restore(ctx context.Context, released map[listenerKey]*portListener) error {
	restored := make(map[listenerKey]*portListener, len(released))
	errs := make([]error, 0, len(released))

	for _, previous := range released {
		errs = append(errs, s.listen(ctx, previous.target, restored))
	}

	for key, portListener := range restored {
		portListener.route.Store(released[key].route.Load())
		s.listeners[key] = portListener
		portListener.serve(&s.wg)
	}

	return errors.Join(errs...)
}

func (s *Server) drop(portListener *portListener) {
	delete(s.listeners, portListener.target.key())
	_ = portListener.Close()
}

// The previous requests are cut off at once; the timeout only bounds the wait
// for handlers that ignore their context.
func (s *Server) retire(ctx context.Context, previous *requests) <-chan struct{} {
	ctx = context.WithoutCancel(ctx)

	previous.interrupted.Store(true)

	idle, err := previous.stop()
	if err != nil {
		telemetry.Error(ctx, "failed to close connections on restart", telemetry.Err(err))
	}

	retired := make(chan struct{})
	stopped := s.stopped

	s.wg.Go(func() {
		defer close(retired)

		select {
		case <-idle:
		case <-stopped:
		case <-time.After(s.shutdownTimeout):
			telemetry.Warn(ctx, "interrupted requests did not stop before the shutdown timeout")
		}
	})

	return retired
}

func (s *Server) release() ([]*portListener, *requests) {
	s.mu.Lock()
	defer s.mu.Unlock()

	listeners := slices.Collect(maps.Values(s.listeners))
	current := s.requests

	clear(s.listeners)
	s.requests = newRequests()

	close(s.stopped)
	s.stopped = make(chan struct{})

	return listeners, current
}

func closeListeners(listeners map[listenerKey]*portListener) {
	for _, portListener := range listeners {
		_ = portListener.closeListener()
	}
}
