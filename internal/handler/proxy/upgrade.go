package proxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"

	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/urlreplacer"
)

var errUpstreamNotWritable = errors.New("upstream switched protocols without a writable connection")

func isProtocolSwitch(request *http.Request, response *http.Response) bool {
	return response.StatusCode == http.StatusSwitchingProtocols && infra.IsUpgrade(request.Header)
}

func (h *Handler) switchProtocols(
	original *http.Response,
	target http.ResponseWriter,
	replacer *urlreplacer.Replacer,
	req *http.Request,
) error {
	upstream, ok := original.Body.(io.ReadWriteCloser)
	if !ok {
		helpers.MustClose(original.Body)

		return errUpstreamNotWritable
	}

	err := copyResponseHeaders(original, target, replacer)
	if err != nil {
		helpers.MustClose(upstream)

		return err
	}

	infra.WriteRequestCORSHeaders(target.Header(), req)

	target.WriteHeader(http.StatusSwitchingProtocols)

	client, buffered, err := http.NewResponseController(target).Hijack()
	if err != nil {
		_ = upstream.Close()

		return fmt.Errorf("failed to take over the client connection: %w", err)
	}

	tunnel(req.Context(), client, buffered.Reader, upstream)

	return nil
}

func tunnel(ctx context.Context, client net.Conn, clientReader io.Reader, upstream io.ReadWriteCloser) {
	closeBoth := func() {
		_ = client.Close()
		_ = upstream.Close()
	}

	stop := context.AfterFunc(ctx, closeBoth)
	defer stop()

	sent := make(chan struct{})

	go func() {
		pipe(upstream, clientReader)
		closeBoth()
		close(sent)
	}()

	pipe(client, upstream)
	closeBoth()

	<-sent
}

func pipe(target io.Writer, source io.Reader) {
	buffer, _ := copyBuffers.Get().(*[]byte)
	defer copyBuffers.Put(buffer)

	_, _ = io.CopyBuffer(target, source, *buffer)
}
