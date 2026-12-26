package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
)

const readHeaderTimeout = 30 * time.Second

type handleFunc func(route *route, writer http.ResponseWriter, request *contracts.Request)

type route struct {
	handler  contracts.Handler
	requests *requests
}

var unavailable = &route{
	handler: infra.HandlerFunc(func(writer contracts.ResponseWriter, request *contracts.Request) error {
		infra.WriteCORSHeaders(writer.Header(), request.Header.Get("Origin"))
		writer.Header().Set("Connection", "close")
		writer.WriteHeader(http.StatusServiceUnavailable)

		return nil
	}),
}

type connKey struct{}

type connection struct {
	net.Conn

	cancel context.CancelFunc
}

func (c *connection) Close() error {
	defer c.cancel()

	return c.Conn.Close()
}

type portListener struct {
	http.Server

	target   Target
	listener net.Listener
	route    atomic.Pointer[route]
	handle   handleFunc
}

func listen(ctx context.Context, target Target, tlsConfig *tls.Config, handle handleFunc) (*portListener, error) {
	_, span := telemetry.Start(ctx, "server.listen")
	defer span.End()

	span.SetAttributes(
		semconv.ServerAddress(target.Address),
		attribute.Bool("uncors.tls", target.EnableTLS),
	)

	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", target.Address)
	if err != nil {
		_, port, _ := net.SplitHostPort(target.Address)
		err = fmt.Errorf("cannot listen on port %s: %w", port, err)
		telemetry.Fail(span, err)

		return nil, err
	}

	if target.EnableTLS {
		listener = tls.NewListener(listener, tlsConfig)
	}

	base := context.WithoutCancel(ctx)
	portListener := &portListener{
		target:   target,
		listener: listener,
		handle:   handle,
	}
	portListener.BaseContext = func(net.Listener) context.Context { return base }
	portListener.ConnContext = withConn
	portListener.ReadHeaderTimeout = readHeaderTimeout
	portListener.Handler = http.HandlerFunc(portListener.dispatch)

	return portListener, nil
}

func withConn(ctx context.Context, conn net.Conn) context.Context {
	if tlsConn, ok := conn.(*tls.Conn); ok {
		conn = tlsConn.NetConn()
	}

	ctx, cancel := context.WithCancel(ctx)

	return context.WithValue(ctx, connKey{}, &connection{
		Conn:   conn,
		cancel: cancel,
	})
}

// Shutdown and Close also close the listener itself: Serve runs on its own
// goroutine and may not have taken the listener over yet.
func (l *portListener) Shutdown(ctx context.Context) error {
	return errors.Join(ignoreClosed(l.Server.Shutdown(ctx)), l.closeListener())
}

func (l *portListener) Close() error {
	return errors.Join(ignoreClosed(l.Server.Close()), l.closeListener())
}

func (l *portListener) serve(waitGroup *sync.WaitGroup) {
	waitGroup.Go(func() {
		err := l.Serve(l.listener)
		if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			telemetry.Error(l.BaseContext(l.listener), "listener stopped", telemetry.Err(err))
		}
	})
}

func (l *portListener) dispatch(writer http.ResponseWriter, request *http.Request) {
	conn, _ := request.Context().Value(connKey{}).(net.Conn)

	current := l.route.Load()
	for !current.requests.acquire(conn) {
		next := l.route.Load()
		if next == current {
			l.handle(unavailable, writer, request)

			return
		}

		current = next
	}

	defer current.requests.release(conn)

	l.handle(current, writer, request)
}

func (l *portListener) closeListener() error {
	return ignoreClosed(l.listener.Close())
}

func ignoreClosed(err error) error {
	if errors.Is(err, net.ErrClosed) {
		return nil
	}

	return err
}
