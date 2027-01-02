package mock

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/evg4b/uncors/internal/events"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/headers"
	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/spf13/afero"
)

//go:generate go tool options-gen -from-struct=Handler -out-setter-name=HandlerOption -defaults-from=var=defaultHandler
type Handler struct {
	response *config.Response `option:"mandatory"`
	fs       afero.Fs         `option:"mandatory"`
	after    func(duration time.Duration) <-chan time.Time
}

const contentTypeSniffLen = 512

var ErrResponseIsNotDefined = errors.New("response is not defined")

var defaultHandler = Handler{after: time.After}

func (h *Handler) ServeHTTP(writer contracts.ResponseWriter, request *contracts.Request) error {
	events.Claim(request.Context(), events.HandlerMock)

	if h.waitDelay(writer, request) {
		return nil
	}

	return h.writeResponse(writer, request)
}

func (h *Handler) writeResponse(writer contracts.ResponseWriter, request *contracts.Request) error {
	writer = infra.NewCORSWriter(writer, request)
	header := writer.Header()
	response := h.response

	for key, value := range response.Headers {
		header.Set(key, value)
	}

	switch {
	case response.IsFile():
		return h.serveFileContent(writer, request)
	case response.IsRaw(), !helpers.BodyAllowed(helpers.NormalizeStatusCode(response.Code)):
		return h.serveRawContent(writer)
	default:
		return ErrResponseIsNotDefined
	}
}

func (h *Handler) serveRawContent(writer http.ResponseWriter) error {
	response := h.response

	code := helpers.NormalizeStatusCode(response.Code)
	if !helpers.BodyAllowed(code) {
		writer.WriteHeader(code)

		return nil
	}

	header := writer.Header()
	if header.Get(headers.ContentType) == "" {
		sniff := response.Raw
		if len(sniff) > contentTypeSniffLen {
			sniff = sniff[:contentTypeSniffLen]
		}

		contentType := http.DetectContentType([]byte(sniff))
		header.Set(headers.ContentType, contentType)
	}

	writer.WriteHeader(code)

	_, err := fmt.Fprint(writer, response.Raw)
	if err != nil {
		return fmt.Errorf("failed to write mock response: %w", err)
	}

	return nil
}

func (h *Handler) serveFileContent(writer http.ResponseWriter, request *http.Request) error {
	fileName := h.response.File

	file, err := h.fs.OpenFile(fileName, os.O_RDONLY, os.ModePerm)
	if err != nil {
		return fmt.Errorf("failed to open file %s: %w", fileName, err)
	}

	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return fmt.Errorf("failed to receive file information: %w", err)
	}

	code := helpers.NormalizeStatusCode(h.response.Code)
	if code == http.StatusOK {
		http.ServeContent(writer, request, stat.Name(), stat.ModTime(), file)

		return nil
	}

	return writeFileWithStatus(writer, file, stat, code)
}

func writeFileWithStatus(writer http.ResponseWriter, file io.Reader, stat os.FileInfo, code int) error {
	header := writer.Header()

	body := file

	if header.Get(headers.ContentType) == "" {
		contentType := mime.TypeByExtension(filepath.Ext(stat.Name()))
		if contentType == "" {
			sniff := make([]byte, contentTypeSniffLen)

			read, err := io.ReadFull(file, sniff)
			if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				return fmt.Errorf("failed to read file: %w", err)
			}

			contentType = http.DetectContentType(sniff[:read])
			body = io.MultiReader(bytes.NewReader(sniff[:read]), file)
		}

		header.Set(headers.ContentType, contentType)
	}

	if !helpers.BodyAllowed(code) {
		writer.WriteHeader(code)

		return nil
	}

	if header.Get(headers.ContentLength) == "" {
		header.Set(headers.ContentLength, strconv.FormatInt(stat.Size(), 10))
	}

	writer.WriteHeader(code)

	_, err := io.Copy(writer, body)
	if err != nil {
		return fmt.Errorf("failed to write file content: %w", err)
	}

	return nil
}

func (h *Handler) waitDelay(writer contracts.ResponseWriter, request *contracts.Request) bool {
	if h.response.Delay <= 0 {
		return false
	}

	select {
	case <-request.Context().Done():
		writer.WriteHeader(http.StatusServiceUnavailable)

		return true
	case <-h.after(h.response.Delay):
		return false
	}
}
