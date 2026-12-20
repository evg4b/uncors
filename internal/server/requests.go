package server

import (
	"errors"
	"net"
	"sync"
	"sync/atomic"
)

type requests struct {
	mu      sync.Mutex
	active  int
	conns   map[net.Conn]int
	retired bool
	idle    chan struct{}

	interrupted atomic.Bool
}

func newRequests() *requests {
	return &requests{
		conns: map[net.Conn]int{},
		idle:  make(chan struct{}),
	}
}

func (r *requests) acquire(conn net.Conn) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.retired {
		return false
	}

	r.active++
	r.conns[conn]++

	return true
}

func (r *requests) release(conn net.Conn) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.active--

	r.conns[conn]--
	if r.conns[conn] <= 0 {
		delete(r.conns, conn)
	}

	if r.retired && r.active == 0 {
		close(r.idle)
	}
}

func (r *requests) stop() (<-chan struct{}, error) {
	r.mu.Lock()

	if !r.retired {
		r.retired = true
		if r.active == 0 {
			close(r.idle)
		}
	}

	conns := make([]net.Conn, 0, len(r.conns))
	for conn := range r.conns {
		conns = append(conns, conn)
	}
	r.mu.Unlock()

	var errs []error

	for _, conn := range conns {
		err := conn.Close()
		if err != nil && !errors.Is(err, net.ErrClosed) {
			errs = append(errs, err)
		}
	}

	return r.idle, errors.Join(errs...)
}
