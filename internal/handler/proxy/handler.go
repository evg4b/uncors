package proxy

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/tracking"

	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/headers"
	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/urlreplacer"
	"github.com/evg4b/uncors/pkg/urlt"
)

//go:generate go tool options-gen -from-struct=Handler -out-setter-name=HandlerOption
type Handler struct {
	http contracts.HTTPClient `option:"mandatory"`
}

func (h *Handler) ServeHTTP(response contracts.ResponseWriter, request *contracts.Request) error {
	tracking.Claim(request.Context(), events.HandlerProxy)

	return h.handle(response, request)
}

func (h *Handler) handle(resp http.ResponseWriter, req *http.Request) error {
	replacers, err := urlreplacer.FromContext(req.Context())
	if err != nil {
		return err
	}

	originalRequest, err := h.makeOriginalRequest(req, replacers.Target)
	if err != nil {
		return fmt.Errorf("failed to create request to original source: %w", err)
	}

	originalResponse, err := h.http.Do(originalRequest)
	if err != nil {
		return fmt.Errorf("failed to execute request: %w", err)
	}

	if isProtocolSwitch(req, originalResponse) {
		return h.switchProtocols(originalResponse, resp, replacers.Source, req)
	}

	defer helpers.MustClose(originalResponse.Body)

	err = h.makeUncorsResponse(originalResponse, resp, replacers.Source, req)
	if err != nil {
		return fmt.Errorf("failed to make uncors response: %w", err)
	}

	return nil
}

func (h *Handler) makeOriginalRequest(
	req *http.Request,
	replacer *urlreplacer.Replacer,
) (*http.Request, error) {
	url, err := replacer.Replace(urlt.URL_String(req.URL))
	if err != nil {
		return nil, fmt.Errorf("failed to replace URL: %w", err)
	}

	originalRequest, err := http.NewRequestWithContext(req.Context(), req.Method, url, req.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to make request to original server: %w", err)
	}

	originalRequest.ContentLength = req.ContentLength

	copyHeaders(req.Header, originalRequest.Header, modificationsMap{
		headers.Origin:  replacer.ReplaceSoft,
		headers.Referer: replacer.ReplaceSoft,
	})

	removeHopByHopHeaders(originalRequest.Header)

	if infra.HasToken(req.Header.Values(headers.TE), "trailers") {
		originalRequest.Header.Set(headers.TE, "trailers")
	}

	if infra.IsUpgrade(req.Header) {
		originalRequest.Header.Set(connectionHeader, "Upgrade")
		originalRequest.Header.Set(headers.Upgrade, req.Header.Get(headers.Upgrade))
	}

	return originalRequest, nil
}

func (h *Handler) makeUncorsResponse(
	original *http.Response,
	target http.ResponseWriter,
	replacer *urlreplacer.Replacer,
	req *http.Request,
) error {
	err := copyResponseHeaders(original, target, replacer)
	if err != nil {
		return err
	}

	removeHopByHopHeaders(target.Header())

	if hasNoBody(req, original) {
		if length := original.Header.Get(headers.ContentLength); length != "" {
			target.Header().Set(headers.ContentLength, length)
		}
	}

	infra.WriteRequestCORSHeaders(target.Header(), req)

	target.WriteHeader(original.StatusCode)

	if !isStreaming(original) {
		return copyBody(target, original.Body)
	}

	controller := http.NewResponseController(target)
	_ = controller.Flush()

	return copyBody(flushWriter{
		writer:     target,
		controller: controller,
	}, original.Body)
}

func hasNoBody(request *http.Request, response *http.Response) bool {
	return request.Method == http.MethodHead || response.StatusCode == http.StatusNotModified
}

func isStreaming(response *http.Response) bool {
	if response.ContentLength == -1 {
		return true
	}

	mediaType, _, _ := strings.Cut(response.Header.Get(headers.ContentType), ";")

	return strings.EqualFold(strings.TrimSpace(mediaType), "text/event-stream")
}

type flushWriter struct {
	writer     io.Writer
	controller *http.ResponseController
}

func (w flushWriter) Write(data []byte) (int, error) {
	written, err := w.writer.Write(data)
	if err != nil {
		return written, err
	}

	_ = w.controller.Flush()

	return written, nil
}

const copyBufferSize = 32 * 1024

// copyBuffers holds the buffers bodies are copied through. Neither an
// upstream body nor the response writer offers a fast path, so io.Copy would
// allocate a buffer for every response.
var copyBuffers = sync.Pool{
	New: func() any {
		buffer := make([]byte, copyBufferSize)

		return &buffer
	},
}

func copyBody(target io.Writer, body io.Reader) error {
	buffer, _ := copyBuffers.Get().(*[]byte)
	defer copyBuffers.Put(buffer)

	_, err := io.CopyBuffer(target, body, *buffer)
	if err != nil {
		return fmt.Errorf("failed to copy body to response: %w", err)
	}

	return nil
}
