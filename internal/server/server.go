package server

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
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

	mu              sync.Mutex
	listeners       map[listenerKey]*portListener
	requests        *requests
	retiring        map[*requests]struct{}
	closing         map[*portListener]struct{}
	tlsConfig       *tls.Config
	publisher       events.Publisher
	pipeline        pipeline
	shutdownTimeout time.Duration
}

func New(getCertificate func(*tls.ClientHelloInfo) (*tls.Certificate, error), publisher events.Publisher) *Server {
	return &Server{
		listeners: map[listenerKey]*portListener{},
		retiring:  map[*requests]struct{}{},
		closing:   map[*portListener]struct{}{},
		tlsConfig: &tls.Config{
			MinVersion:     tls.VersionTLS12,
			GetCertificate: getCertificate,
		},
		publisher:       publisher,
		pipeline:        pipeline{publisher: publisher},
		shutdownTimeout: shutdownTimeout,
	}
}

func (s *Server) Start(ctx context.Context, targets []Target) error {
	return telemetry.Run(ctx, "server.start", func(spanCtx context.Context) error {
		_, err := s.apply(ctx, spanCtx, targets)

		return err
	})
}

func (s *Server) Shutdown(ctx context.Context) error {
	return telemetry.Run(ctx, "server.shutdown", s.shutdown)
}

func (s *Server) Restart(ctx context.Context, targets []Target) (<-chan struct{}, error) {
	s.wg.Add(1)
	defer s.wg.Done()

	var retired <-chan struct{}

	err := telemetry.Run(ctx, "server.restart", func(spanCtx context.Context) error {
		var err error

		retired, err = s.apply(ctx, spanCtx, targets)

		return err
	})

	return retired, err
}

func (s *Server) Wait() {
	s.wg.Wait()
}

func (s *Server) Close() error {
	listeners, retiring, current := s.release()

	var errs []error

	for _, portListener := range listeners {
		err := portListener.Close()
		if err != nil {
			errs = append(errs, err)
		}
	}

	abort(retiring)

	if current != nil {
		current.retire()
	}

	return errors.Join(errs...)
}

// ctx is the listeners' base context; spanCtx carries the server.start span.
//
// Every target is bound before any is served, so a start that fails leaves
// nothing listening.
func (s *Server) apply(ctx, spanCtx context.Context, targets []Target) (<-chan struct{}, error) {
	trace.SpanFromContext(spanCtx).SetAttributes(attribute.Int("uncors.listeners", len(targets)))

	listenTo := func(target Target) (*portListener, error) {
		return listen(ctx, spanCtx, target, s.tlsConfig, s.pipeline.handle)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	held := make(map[string]*portListener, len(s.listeners))
	for _, portListener := range s.listeners {
		held[portListener.target.Address] = portListener
	}

	fresh := make(map[listenerKey]*portListener, len(targets))
	switched := make([]Target, 0, len(targets))

	var errs []error

	for _, target := range targets {
		if _, ok := s.listeners[target.key()]; ok {
			continue
		}

		if _, ok := held[target.Address]; ok {
			switched = append(switched, target)

			continue
		}

		portListener, err := listenTo(target)
		if err != nil {
			errs = append(errs, err)

			continue
		}

		fresh[target.key()] = portListener
	}

	if len(errs) > 0 {
		closeListeners(fresh)

		return nil, errors.Join(errs...)
	}

	released := make([]*portListener, 0, len(switched))

	for _, target := range switched {
		previous := held[target.Address]
		released = append(released, previous)
		s.retireListener(previous)

		portListener, err := listenTo(target)
		if err != nil {
			closeListeners(fresh)

			return nil, errors.Join(err, s.restore(released, listenTo))
		}

		fresh[target.key()] = portListener
	}

	return s.swap(ctx, targets, fresh), nil
}

func (s *Server) swap(ctx context.Context, targets []Target, fresh map[listenerKey]*portListener) <-chan struct{} {
	current := newRequests()
	wanted := make(map[listenerKey]struct{}, len(targets))

	for _, target := range targets {
		wanted[target.key()] = struct{}{}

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
		if _, ok := wanted[key]; !ok {
			s.retireListener(portListener)
		}
	}

	for key, portListener := range fresh {
		s.listeners[key] = portListener
		portListener.serve(&s.wg)
	}

	previous := s.requests
	s.requests = current

	if previous == nil {
		return nil
	}

	return s.retire(ctx, previous)
}

func (s *Server) restore(released []*portListener, listenTo func(Target) (*portListener, error)) error {
	var errs []error

	for _, previous := range released {
		portListener, err := listenTo(previous.target)
		if err != nil {
			errs = append(errs, err)

			continue
		}

		portListener.route.Store(previous.route.Load())
		s.listeners[previous.target.key()] = portListener
		portListener.serve(&s.wg)
	}

	return errors.Join(errs...)
}

func (s *Server) retireListener(portListener *portListener) {
	delete(s.listeners, portListener.target.key())
	_ = portListener.closeListener()
	s.closing[portListener] = struct{}{}

	s.wg.Go(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), s.shutdownTimeout)
		defer cancel()

		err := portListener.drain(shutdownCtx)
		if err != nil {
			_ = portListener.Close()
		}

		portListener.cancel()

		s.mu.Lock()
		delete(s.closing, portListener)
		s.mu.Unlock()
	})
}

// The previous requests are cut off at once; the timeout only bounds the wait
// for handlers that ignore their context.
func (s *Server) retire(ctx context.Context, previous *requests) <-chan struct{} {
	retired := make(chan struct{})
	idle := s.interrupt(ctx, previous)
	s.retiring[previous] = struct{}{}

	ctx = context.WithoutCancel(ctx)

	s.wg.Go(func() {
		defer close(retired)

		timer := time.NewTimer(s.shutdownTimeout)
		defer timer.Stop()

		select {
		case <-idle:
		case <-previous.aborted:
		case <-timer.C:
			telemetry.Warn(ctx, "interrupted requests did not stop before the shutdown timeout")
		}

		s.mu.Lock()
		delete(s.retiring, previous)
		s.mu.Unlock()
	})

	return retired
}

func (s *Server) shutdown(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, s.shutdownTimeout)
	defer cancel()

	listeners, retiring, current := s.release()

	var (
		waitGroup sync.WaitGroup
		errsMu    sync.Mutex
		errs      []error
	)

	for _, portListener := range listeners {
		waitGroup.Go(func() {
			err := portListener.Shutdown(ctx)
			if err != nil {
				errsMu.Lock()
				defer errsMu.Unlock()

				errs = append(errs, err)
			}
		})
	}

	waitGroup.Wait()
	abort(retiring)

	if current != nil {
		errs = append(errs, current.drain(ctx))
	}

	return errors.Join(errs...)
}

func (s *Server) release() ([]*portListener, []*requests, *requests) {
	s.mu.Lock()
	defer s.mu.Unlock()

	listeners := make([]*portListener, 0, len(s.listeners)+len(s.closing))
	for _, portListener := range s.listeners {
		listeners = append(listeners, portListener)
	}

	for portListener := range s.closing {
		listeners = append(listeners, portListener)
	}

	retiring := make([]*requests, 0, len(s.retiring))
	for previous := range s.retiring {
		retiring = append(retiring, previous)
	}

	current := s.requests

	clear(s.listeners)
	s.requests = nil

	return listeners, retiring, current
}

func (s *Server) interrupt(ctx context.Context, previous *requests) <-chan struct{} {
	ctx, span := telemetry.Start(ctx, "server.interrupt")
	defer span.End()

	idle, err := previous.interrupt()
	if err != nil {
		telemetry.Fail(span, err)
		telemetry.Error(ctx, "failed to close connections on restart", telemetry.Err(err))
		s.publisher.Publish(events.Notice{
			Level: events.NoticeError,
			Text:  "Failed to close connections on restart: " + err.Error(),
		})
	}

	return idle
}

func abort(retiring []*requests) {
	for _, previous := range retiring {
		previous.abort()
	}
}

func closeListeners(listeners map[listenerKey]*portListener) {
	for _, portListener := range listeners {
		_ = portListener.closeListener()
	}
}
