package cache

import (
	"bytes"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/tracking"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/headers"
	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/urlreplacer"
	"github.com/evg4b/uncors/pkg/urlt"
)

const ageHeader = "Age"

type Middleware struct {
	cache     contracts.Cache
	methods   []string
	pathGlobs config.CacheGlobs
}

func NewMiddleware(store contracts.Cache, options ...MiddlewareOption) *Middleware {
	return helpers.ApplyOptions(&Middleware{cache: store}, options)
}

func (m *Middleware) ServeHTTP(writer contracts.ResponseWriter, request *contracts.Request, next contracts.Next) error {
	isCacheable, err := m.isCacheableRequest(request)
	if err != nil {
		return err
	}

	if !isCacheable {
		return next(writer, request)
	}

	return m.cacheRequest(writer, request, next)
}

func (m *Middleware) cacheRequest(
	writer contracts.ResponseWriter,
	request *contracts.Request,
	next contracts.Next,
) error {
	cacheKey := m.extractCacheKey(request)

	if m.serveCached(writer, request, cacheKey) {
		return nil
	}

	writer.EnableBodyCapture()

	err := next(writer, request)
	if err != nil || request.Context().Err() != nil {
		// The captured body may be truncated: an upstream reset or a client
		// disconnect can interrupt a response whose 2xx status is already sent.
		return err
	}

	m.storeResponse(request, cacheKey, writer.Captured())

	return nil
}

func (m *Middleware) serveCached(writer contracts.ResponseWriter, request *contracts.Request, baseKey string) bool {
	cachedResponse := m.getCachedResponse(request, baseKey)
	if cachedResponse == nil {
		return false
	}

	tracking.Claim(request.Context(), events.HandlerCache)
	m.writeCachedResponse(writer, request, cachedResponse)

	return true
}

func isStorable(capture contracts.ResponseCapture) bool {
	return helpers.Is2xxCode(capture.StatusCode) &&
		capture.StatusCode != http.StatusPartialContent &&
		!capture.Truncated &&
		len(capture.Header[headers.SetCookie]) == 0 &&
		!forbidsStoring(capture.Header) &&
		!infra.HasToken(capture.Header[headers.Vary], anyValue)
}

func (m *Middleware) storeResponse(request *contracts.Request, baseKey string, capture contracts.ResponseCapture) {
	if !isStorable(capture) {
		return
	}

	vary := varyNames(capture.Header)

	stored := m.cache.Set(variantKey(baseKey, vary, request.Header), contracts.CachedResponse{
		Code:    capture.StatusCode,
		Body:    bytes.Clone(capture.Body),
		Headers: storedHeaders(capture.Header),
		Stored:  time.Now(),
	})
	if stored && len(vary) > 0 {
		m.cache.Set(baseKey, contracts.CachedResponse{Vary: vary})
	}
}

func storedHeaders(header http.Header) []contracts.CachedHeader {
	cached := make([]contracts.CachedHeader, 0, len(header))

	for name, values := range header {
		if name == headers.SetCookie || infra.IsCORSHeader(name) {
			continue
		}

		cached = append(cached, contracts.CachedHeader{
			Name:  name,
			Value: values,
		})
	}

	sort.Slice(cached, func(i, j int) bool {
		return cached[i].Name < cached[j].Name
	})

	return cached
}

func (m *Middleware) writeCachedResponse(
	writer contracts.ResponseWriter,
	request *contracts.Request,
	cachedResponse *contracts.CachedResponse,
) {
	header := writer.Header()

	for _, cachedHeader := range cachedResponse.Headers {
		for _, value := range cachedHeader.Value {
			header.Add(cachedHeader.Name, value)
		}
	}

	upstreamAge, _ := strconv.ParseInt(header.Get(ageHeader), 10, 64)
	header.Set(ageHeader, strconv.FormatInt(upstreamAge+int64(time.Since(cachedResponse.Stored)/time.Second), 10))

	infra.WriteRequestCORSHeaders(header, request)

	writer.WriteHeader(cachedResponse.Code)

	if len(cachedResponse.Body) > 0 {
		_, _ = writer.Write(cachedResponse.Body)
	}
}

func (m *Middleware) isCacheableRequest(request *contracts.Request) (bool, error) {
	if !slices.Contains(m.methods, request.Method) {
		return false, nil
	}

	for _, pattern := range m.pathGlobs {
		ok, err := doublestar.PathMatch(pattern, request.URL.Path)
		if err != nil {
			return false, err
		}

		if ok {
			return true, nil
		}
	}

	return false, nil
}

func (m *Middleware) extractCacheKey(request *contracts.Request) string {
	requestURL := request.URL

	var upstream string

	replacers, err := urlreplacer.FromContext(request.Context())
	if err == nil {
		upstream = replacers.Upstream
	}

	// The store is shared by every mapping of a configuration generation, so the
	// key must identify the listener (scheme and port), not just the host name,
	// and the upstream host the request goes to.
	return fmt.Sprintf("[%s]%s://%s%s?%s#%s>%s",
		request.Method, requestURL.Scheme, strings.ToLower(requestURL.Host), requestURL.Path,
		urlt.URL_Query(requestURL).Encode(), acceptEncoding(request.Header), upstream)
}

func (m *Middleware) getCachedResponse(request *contracts.Request, baseKey string) *contracts.CachedResponse {
	cachedResponse, ok := m.cache.Get(baseKey)
	if !ok {
		return nil
	}

	if len(cachedResponse.Vary) == 0 {
		return &cachedResponse
	}

	variant, ok := m.cache.Get(variantKey(baseKey, cachedResponse.Vary, request.Header))
	if !ok || len(variant.Vary) > 0 {
		return nil
	}

	return &variant
}

type MiddlewareOption = func(*Middleware)

func WithMethods(methods []string) MiddlewareOption {
	return func(m *Middleware) {
		m.methods = methods
	}
}

func WithGlobs(globs config.CacheGlobs) MiddlewareOption {
	return func(m *Middleware) {
		m.pathGlobs = globs
	}
}
