package infra

import (
	"net/http"
	"slices"
	"strings"

	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/headers"
	"github.com/evg4b/uncors/internal/tracking"
)

const (
	allowMethods = "GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS"
	maxAge       = "86400"
	anyValue     = "*"
	dateHeader   = "Date"

	corsHeaderPrefix       = "Access-Control-"
	exposedHeadersCapacity = 32
)

func WriteRequestCORSHeaders(header http.Header, request *http.Request) {
	switch {
	case tracking.OriginRejected(request.Context()):
		WithholdCORSHeaders(header)
	case strings.EqualFold(request.Method, http.MethodOptions):
		WriteCORSHeadersForOptions(header, request.Header)
	default:
		WriteCORSHeaders(header, request.Header.Get(headers.Origin))
	}
}

func WithholdCORSHeaders(header http.Header) {
	for name := range header {
		if IsCORSHeader(name) {
			delete(header, name)
		}
	}

	addVary(header, headers.Origin)
}

func WriteCORSHeaders(header http.Header, origin string) {
	writeCORSHeaders(header, origin)
	writeExposeHeaders(header, origin)
}

func writeCORSHeaders(header http.Header, origin string) {
	if origin != "" {
		header.Set(headers.AccessControlAllowOrigin, origin)
		addVary(header, headers.Origin)
	} else {
		header.Set(headers.AccessControlAllowOrigin, anyValue)
	}

	header.Set(headers.AccessControlAllowCredentials, "true")
	header.Set(headers.AccessControlAllowMethods, allowMethods)
	header.Set(headers.AccessControlMaxAge, maxAge)
	header.Del(headers.AccessControlAllowHeaders)
	header.Del(headers.AccessControlExposeHeaders)
}

func writeExposeHeaders(header http.Header, origin string) {
	if origin == "" {
		header.Set(headers.AccessControlExposeHeaders, anyValue)

		return
	}

	header.Set(headers.AccessControlExposeHeaders, exposedHeaders(header))
}

func exposedHeaders(header http.Header) string {
	names := append(make([]string, 0, exposedHeadersCapacity), dateHeader)

	for name := range header {
		if name != dateHeader && isExposedHeader(name) {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	return strings.Join(names, ", ")
}

func isExposedHeader(name string) bool {
	switch name {
	case headers.CacheControl,
		headers.ContentLanguage,
		headers.ContentLength,
		headers.ContentType,
		headers.Expires,
		headers.LastModified,
		headers.Pragma,
		headers.SetCookie,
		"Set-Cookie2":
		return false
	}

	return !IsCORSHeader(name)
}

func IsCORSHeader(name string) bool {
	return len(name) >= len(corsHeaderPrefix) && strings.EqualFold(name[:len(corsHeaderPrefix)], corsHeaderPrefix)
}

func addVary(header http.Header, name string) {
	if HasToken(header[headers.Vary], anyValue) || HasToken(header[headers.Vary], name) {
		return
	}

	header.Add(headers.Vary, name)
}

type preflightHeader struct {
	response     string
	request      string
	defaultValue string
}

var preflightHeaders = []preflightHeader{
	{headers.AccessControlAllowOrigin, headers.Origin, anyValue},
	{headers.AccessControlAllowMethods, headers.AccessControlRequestMethod, allowMethods},
	{headers.AccessControlAllowHeaders, headers.AccessControlRequestHeaders, anyValue},
}

func WriteCORSHeadersForOptions(respHeader, reqHeader http.Header) {
	for _, item := range preflightHeaders {
		if value := reqHeader.Get(item.request); value != "" {
			respHeader.Set(item.response, value)
			addVary(respHeader, item.request)
		} else {
			respHeader.Set(item.response, item.defaultValue)
		}
	}

	respHeader.Set(headers.AccessControlAllowCredentials, "true")
	respHeader.Set(headers.AccessControlMaxAge, maxAge)
	respHeader.Set(headers.AccessControlExposeHeaders, anyValue)
}

type CORSWriter struct {
	contracts.ResponseWriter

	origin   string
	rejected bool
	exposed  bool
}

func NewCORSWriter(writer contracts.ResponseWriter, request *http.Request) *CORSWriter {
	corsWriter := &CORSWriter{
		ResponseWriter: writer,
		origin:         request.Header.Get(headers.Origin),
		rejected:       tracking.OriginRejected(request.Context()),
	}

	if !corsWriter.rejected {
		writeCORSHeaders(writer.Header(), corsWriter.origin)
	}

	return corsWriter
}

func (w *CORSWriter) WriteHeader(statusCode int) {
	w.ExposeHeaders()
	w.ResponseWriter.WriteHeader(statusCode)
}

func (w *CORSWriter) Write(data []byte) (int, error) {
	w.ExposeHeaders()

	return w.ResponseWriter.Write(data)
}

func (w *CORSWriter) ExposeHeaders() {
	if w.exposed {
		return
	}

	w.exposed = true

	header := w.Header()
	if w.rejected {
		WithholdCORSHeaders(header)

		return
	}

	if len(header[headers.AccessControlExposeHeaders]) == 0 {
		writeExposeHeaders(header, w.origin)
	}
}

func (w *CORSWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
