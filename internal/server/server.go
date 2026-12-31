package server

import (
	"context"
	"crypto/tls"
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/events"
)

const shutdownTimeout = 15 * time.Second

type Target struct {
	Address   string
	Handler   contracts.Handler
	EnableTLS bool
	TLSHosts  []string
}

type Generation interface {
	Targets() []Target
	Close() error
	Discard() error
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

	// Serializes Apply, Shutdown and Close for their whole duration: guarding
	// only the generation swap lets overlapping restarts orphan listeners.
	mu         sync.Mutex
	listeners  map[listenerKey]*portListener
	requests   *requests
	generation Generation
	tlsHosts   []string
	stopped    chan struct{}

	certs           contracts.CertsManager
	tlsConfig       *tls.Config
	publisher       events.Publisher
	nextID          atomic.Uint64
	shutdownTimeout time.Duration
}

func New(manager contracts.CertsManager, publisher events.Publisher) *Server {
	return &Server{
		listeners: map[listenerKey]*portListener{},
		requests:  newRequests(),
		stopped:   make(chan struct{}),
		tlsConfig: &tls.Config{
			MinVersion:     tls.VersionTLS12,
			GetCertificate: manager.GetCertificate,
		},
		certs:           manager,
		publisher:       publisher,
		shutdownTimeout: shutdownTimeout,
	}
}

func (s *Server) Apply(ctx context.Context, next Generation, applied events.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	err := s.replace(ctx, next)
	if err != nil {
		return errors.Join(err, next.Discard())
	}

	s.publisher.Publish(applied)

	return nil
}

func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, s.shutdownTimeout)
	defer cancel()

	listeners, current := s.reset()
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

	return errors.Join(err, errors.Join(errs...), s.release())
}

func (s *Server) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	listeners, current := s.reset()

	errs := make([]error, 0, len(listeners))
	for _, portListener := range listeners {
		errs = append(errs, portListener.Close())
	}

	_, err := current.stop()

	return errors.Join(errors.Join(errs...), err, s.release())
}

func (s *Server) Wait() {
	s.wg.Wait()
}

func (s *Server) replace(ctx context.Context, next Generation) error {
	err := ctx.Err()
	if err != nil {
		return err
	}

	targets := next.Targets()

	var tlsHosts []string
	for _, target := range targets {
		tlsHosts = append(tlsHosts, target.TLSHosts...)
	}

	s.certs.SetHosts(slices.Concat(s.tlsHosts, tlsHosts))

	fresh, err := s.listen(ctx, targets)
	if err != nil {
		s.certs.SetHosts(s.tlsHosts)

		return err
	}

	interrupted := s.swap(targets, fresh)
	previous := s.generation

	s.generation = next
	s.tlsHosts = tlsHosts
	s.certs.SetHosts(tlsHosts)

	s.retire(previous, interrupted)

	return nil
}

// Every target is bound before any is served, so a start that fails leaves
// nothing listening.
func (s *Server) listen(ctx context.Context, targets []Target) (map[listenerKey]*portListener, error) {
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

		errs = append(errs, s.bind(ctx, target, fresh))
	}

	err := errors.Join(errs...)
	if err != nil {
		closeListeners(fresh)

		return nil, err
	}

	released := make(map[listenerKey]*portListener, len(switched))

	for _, target := range switched {
		previous := held[target.Address]
		released[previous.target.key()] = previous
		s.drop(previous)

		err = s.bind(ctx, target, fresh)
		if err != nil {
			closeListeners(fresh)

			return nil, errors.Join(err, s.restore(ctx, released))
		}
	}

	return fresh, nil
}

func (s *Server) bind(ctx context.Context, target Target, into map[listenerKey]*portListener) error {
	portListener, err := listen(ctx, target, s.tlsConfig, s.handleRequest)
	if err != nil {
		return err
	}

	into[target.key()] = portListener

	return nil
}

func (s *Server) swap(targets []Target, fresh map[listenerKey]*portListener) *requests {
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

	return previous
}

func (s *Server) restore(ctx context.Context, released map[listenerKey]*portListener) error {
	restored := make(map[listenerKey]*portListener, len(released))
	errs := make([]error, 0, len(released))

	for _, previous := range released {
		errs = append(errs, s.bind(ctx, previous.target, restored))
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

func (s *Server) retire(previous Generation, interrupted *requests) {
	interrupted.interrupted.Store(true)

	idle, _ := interrupted.stop()
	stopped := s.stopped

	s.wg.Go(func() {
		select {
		case <-idle:
		case <-stopped:
		case <-time.After(s.shutdownTimeout):
		}

		err := closeGeneration(previous)
		if err != nil {
			s.publisher.Publish(events.Notice{
				Level: events.NoticeError,
				Text:  "Failed to release the previous configuration: " + err.Error(),
			})
		}
	})
}

func (s *Server) release() error {
	s.wg.Wait()

	current := s.generation
	s.generation = nil
	s.tlsHosts = nil

	return closeGeneration(current)
}

func (s *Server) reset() ([]*portListener, *requests) {
	listeners := slices.Collect(maps.Values(s.listeners))
	current := s.requests

	clear(s.listeners)
	s.requests = newRequests()

	close(s.stopped)
	s.stopped = make(chan struct{})

	return listeners, current
}

func closeGeneration(generation Generation) error {
	if generation == nil {
		return nil
	}

	return generation.Close()
}

func closeListeners(listeners map[listenerKey]*portListener) {
	for _, portListener := range listeners {
		_ = portListener.closeListener()
	}
}
