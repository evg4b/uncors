package generation

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/handler/cache"
	"github.com/evg4b/uncors/internal/handler/har"
	"github.com/evg4b/uncors/internal/handler/mock"
	"github.com/evg4b/uncors/internal/handler/options"
	"github.com/evg4b/uncors/internal/handler/proxy"
	"github.com/evg4b/uncors/internal/handler/rewrite"
	"github.com/evg4b/uncors/internal/handler/router"
	"github.com/evg4b/uncors/internal/handler/script"
	"github.com/evg4b/uncors/internal/handler/static"
	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/server"
	"github.com/evg4b/uncors/internal/shared"
	"github.com/evg4b/uncors/internal/urlreplacer"
	harlib "github.com/evg4b/uncors/pkg/har"
	"github.com/spf13/afero"
)

//go:generate go tool options-gen -from-struct=Generation -out-setter-name=Option -constructor=no -exclude=^(CacheStore|Client|Targets|Releases)$
type Generation struct {
	fs           afero.Fs
	publisher    events.Publisher
	resources    *Resources
	uncorsConfig *config.UncorsConfig

	cacheStore contracts.Cache
	client     *http.Client

	targets  []server.Target
	releases []func(discard bool) error
}

var (
	_ router.Factory    = (*Generation)(nil)
	_ server.Generation = (*Generation)(nil)
)

func NewGeneration(generationOptions ...Option) (*Generation, error) {
	instance := helpers.ApplyOptions(&Generation{
		publisher:    events.NoopPublisher{},
		resources:    NewResources(),
		uncorsConfig: &config.UncorsConfig{},
	}, generationOptions)

	targets, err := instance.build()
	if err != nil {
		return nil, errors.Join(err, instance.Discard())
	}

	instance.targets = targets

	return instance, nil
}

func (g *Generation) Targets() []server.Target {
	return g.targets
}

func (g *Generation) Close() error {
	return g.release(false)
}

func (g *Generation) Discard() error {
	return g.release(true)
}

func (g *Generation) Replacers(mapping config.Mapping) (*urlreplacer.Replacers, error) {
	from, to := mapping.From.String(), mapping.To.String()

	replacers, err := acquire(g, g.resources.replacers, from+" "+to, func() (*urlreplacer.Replacers, error) {
		return urlreplacer.NewReplacers(from, to)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to configure url mappings: %w", err)
	}

	return replacers, nil
}

func (g *Generation) CacheMiddleware(globs config.CacheGlobs) contracts.Middleware {
	return new(cache.NewMiddleware(
		g.cacheStore,
		cache.WithMethods(g.uncorsConfig.Config.Cache.Methods),
		cache.WithGlobs(globs),
	))
}

func (g *Generation) HARMiddleware(harConfig *config.HARConfig) contracts.Middleware {
	writer, _ := acquire(g, g.resources.harFiles, filepath.Clean(harConfig.File), func() (*harlib.Writer, error) {
		return har.NewWriter(harConfig.File, g.fs, har.WithPublisher(g.publisher)), nil
	})

	return new(har.NewMiddleware(writer, har.WithCaptureSecureHeaders(harConfig.CaptureSecureHeaders)))
}

func (g *Generation) StaticMiddleware(path string, dir config.Static) contracts.Middleware {
	return new(static.NewMiddleware(
		afero.NewBasePathFs(g.fs, dir.Dir),
		static.WithIndex(dir.Index),
		static.WithPrefix(path),
	))
}

func (g *Generation) RewriteMiddleware(rewriting *config.Rewrite) contracts.Middleware {
	return rewrite.NewMiddleware(rewriting)
}

func (g *Generation) OptionsMiddleware(cfg config.OptionsHandling) contracts.Middleware {
	return new(options.NewMiddleware(
		options.WithHeaders(cfg.Headers),
		options.WithCode(cfg.Code),
	))
}

func (g *Generation) MockHandler(response *config.Response) contracts.Handler {
	return new(mock.NewHandler(response, g.fs))
}

func (g *Generation) ScriptHandler(scriptConfig *config.Script) contracts.Handler {
	return script.NewHandler(scriptConfig, g.fs)
}

func (g *Generation) ProxyHandler() contracts.Handler {
	return new(proxy.NewHandler(g.client))
}

func (g *Generation) openCache() error {
	cacheConfig := g.uncorsConfig.Config.Cache
	key := fmt.Sprintf("%d %s", cacheConfig.MaxSize, cacheConfig.ExpirationTime)

	store, err := acquire(g, g.resources.caches, key, func() (*cache.RistrettoCache, error) {
		return cache.NewRistrettoCache(cacheConfig.MaxSize, cacheConfig.ExpirationTime)
	})
	if err != nil {
		return err
	}

	g.cacheStore = store

	return nil
}

// Shared by every listener, and by the next generation while the proxy stays
// the same, so upstream connections outlive a reload.
func (g *Generation) openClient() error {
	client, err := acquire(g, g.resources.clients, g.uncorsConfig.Proxy, func() (*http.Client, error) {
		return infra.MakeHTTPClient(g.uncorsConfig.Proxy)
	})
	if err != nil {
		return err
	}

	g.client = client

	return nil
}

func hasCache(mappings config.Mappings) bool {
	return slices.ContainsFunc(mappings, func(mapping config.Mapping) bool {
		return len(mapping.Cache) > 0
	})
}

func (g *Generation) build() ([]server.Target, error) {
	err := g.openClient()
	if err != nil {
		return nil, err
	}

	if hasCache(g.uncorsConfig.Mappings) {
		err = g.openCache()
		if err != nil {
			return nil, err
		}
	}

	groupedMappings, err := g.uncorsConfig.Mappings.GroupByPort()
	if err != nil {
		return nil, err
	}

	targets := make([]server.Target, 0, len(groupedMappings))

	for _, group := range groupedMappings {
		handler, err := router.NewRouter(group.Mappings, g)
		if err != nil {
			return nil, err
		}

		targets = append(targets, server.Target{
			Address:   net.JoinHostPort(config.ListenAddress(), strconv.Itoa(group.Port)),
			Handler:   handler,
			EnableTLS: group.Scheme == "https",
			TLSHosts:  group.Mappings.HTTPSHosts(),
		})
	}

	return targets, nil
}

func acquire[T any](generation *Generation, pool *shared.Shared[T], key string, create func() (T, error)) (T, error) {
	value, err := pool.Acquire(key, create)
	if err != nil {
		return value, err
	}

	generation.releases = append(generation.releases, func(discard bool) error {
		return pool.Release(key, discard)
	})

	return value, nil
}

func (g *Generation) release(discard bool) error {
	errs := make([]error, 0, len(g.releases))

	for _, release := range slices.Backward(g.releases) {
		errs = append(errs, release(discard))
	}

	g.releases = nil
	g.cacheStore = nil
	g.client = nil

	return errors.Join(errs...)
}
