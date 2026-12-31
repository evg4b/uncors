package rewrite

import (
	"net/url"
	"strings"
	"sync"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/tracking"
	"github.com/evg4b/uncors/internal/urlreplacer"
	"github.com/evg4b/uncors/pkg/urlt"
	"github.com/gorilla/mux"
)

type Middleware struct {
	rewrite *config.Rewrite

	mu        sync.Mutex
	replacers map[string]*urlreplacer.Replacers
}

func NewMiddleware(rewrite *config.Rewrite) *Middleware {
	return &Middleware{
		rewrite:   rewrite,
		replacers: map[string]*urlreplacer.Replacers{},
	}
}

func (m *Middleware) ServeHTTP(writer contracts.ResponseWriter, request *contracts.Request, next contracts.Next) error {
	from := request.URL.Path

	m.rewriteURL(request)

	to := request.URL.Path
	if m.rewrite.Host != (urlt.Host{}) {
		to = m.rewrite.Host.String() + to
	}

	tracking.Rewrote(request.Context(), from, to)

	request, err := m.rewriteRequest(request)
	if err != nil {
		return err
	}

	return next(writer, request)
}

func (m *Middleware) rewriteURL(request *contracts.Request) {
	// A reference with a path resolves to the reference's own query, so the
	// original query has to be carried over explicitly.
	clonedURL := &url.URL{
		Path:       replace(m.rewrite.To, mux.Vars(request)),
		RawQuery:   request.URL.RawQuery,
		ForceQuery: request.URL.ForceQuery,
	}
	request.URL = urlt.URL_ResolveReference(request.URL, clonedURL)
}

func (m *Middleware) rewriteRequest(request *contracts.Request) (*contracts.Request, error) {
	if m.rewrite.Host == (urlt.Host{}) {
		return request, nil
	}

	replacers, err := m.replacersFor(request.URL.Scheme+"://"+request.URL.Host, m.rewrite.Host.String())
	if err != nil {
		return nil, err
	}

	return request.WithContext(urlreplacer.WithReplacers(request.Context(), replacers)), nil
}

// replacersFor caches the replacers per request origin: building them
// compiles regular expressions.
func (m *Middleware) replacersFor(origin, rewriteHost string) (*urlreplacer.Replacers, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if cached, ok := m.replacers[origin]; ok {
		return cached, nil
	}

	replacers, err := urlreplacer.NewReplacers(origin, rewriteHost)
	if err != nil {
		return nil, err
	}

	m.replacers[origin] = replacers

	return replacers, nil
}

func replace(template string, data map[string]string) string {
	var builder strings.Builder

	builder.Grow(len(template))

	for {
		start := strings.IndexByte(template, '{')
		if start < 0 {
			break
		}

		length := strings.IndexByte(template[start+1:], '}')
		if length < 0 {
			break
		}

		end := start + 1 + length

		value, ok := data[template[start+1:end]]
		if !ok {
			builder.WriteString(template[:start+1])
			template = template[start+1:]

			continue
		}

		builder.WriteString(template[:start])
		builder.WriteString(value)

		template = template[end+1:]
	}

	builder.WriteString(template)

	return builder.String()
}
