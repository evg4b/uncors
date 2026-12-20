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

	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
)

const readHeaderTimeout = 30 * time.Second

type handleFunc func(handler http.Handler, tracked *requests, writer http.ResponseWriter, request *http.Request)

type route struct {
	handler  http.Handler
	requests *requests
}

type connKey struct{}

type portListener struct {
	http.Server

	target   Target
	listener net.Listener
	route    atomic.Pointer[route]
	handle   handleFunc
	cancel   context.CancelFunc
}

// base is the context TLS handshakes and requests derive from; spanCtx only
// parents the listen span.
func listen(
	base, spanCtx context.Context,
	target Target,
	tlsConfig *tls.Config,
	handle handleFunc,
) (*portListener, error) {
	_, span := telemetry.Start(spanCtx, "server.listen")
	defer span.End()

	span.SetAttributes(
		semconv.ServerAddress(target.Address),
		attribute.Bool("uncors.tls", target.EnableTLS),
	)

	listener, err := bind(base, target, tlsConfig)
	if err != nil {
		telemetry.Fail(span, err)

		return nil, err
	}

	ctx, cancel := context.WithCancel(context.WithoutCancel(base))

	portListener := &portListener{
		target:   target,
		listener: listener,
		handle:   handle,
		cancel:   cancel,
	}
	portListener.BaseContext = func(net.Listener) context.Context {
		return ctx
	}
	portListener.ConnContext = withConn
	portListener.ReadHeaderTimeout = readHeaderTimeout
	portListener.Handler = http.HandlerFunc(portListener.dispatch)

	return portListener, nil
}

func bind(ctx context.Context, target Target, tlsConfig *tls.Config) (net.Listener, error) {
	var listenConfig net.ListenConfig

	listener, err := listenConfig.Listen(ctx, "tcp", target.Address)
	if err != nil {
		_, port, _ := net.SplitHostPort(target.Address)

		return nil, fmt.Errorf("cannot listen on port %s: %w", port, err)
	}

	if target.EnableTLS {
		listener = tls.NewListener(listener, tlsConfig)
	}

	return listener, nil
}

func withConn(ctx context.Context, conn net.Conn) context.Context {
	if tlsConn, ok := conn.(*tls.Conn); ok {
		conn = tlsConn.NetConn()
	}

	return context.WithValue(ctx, connKey{}, conn)
}

// Shutdown and Close also close the listener itself: Serve runs on its own
// goroutine and may not have taken the listener over yet.
func (l *portListener) Shutdown(ctx context.Context) error {
	l.cancel()

	return l.drain(ctx)
}

func (l *portListener) Close() error {
	defer l.cancel()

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
			l.handle(unavailable, nil, writer, request)

			return
		}

		current = next
	}

	defer current.requests.release(conn)

	l.handle(current.handler, current.requests, writer, request)
}

var unavailable = http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
	infra.WriteCORSHeaders(writer.Header(), request.Header.Get("Origin"))
	writer.Header().Set("Connection", "close")
	writer.WriteHeader(http.StatusServiceUnavailable)
})

func (l *portListener) drain(ctx context.Context) error {
	return errors.Join(ignoreClosed(l.Server.Shutdown(ctx)), l.closeListener())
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
