//go:build integration

package integration

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/evg4b/uncors/internal/certs"
	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/generation"
	"github.com/evg4b/uncors/internal/server"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// caValidityDays must stay clear of the proxy's expiration warning threshold
// (7 days); below it every run publishes a warning notice.
const (
	caValidityDays    = 30
	configFilePerm    = 0o600
	configPath        = "/uncors-config.yaml"
	proxyShutdownWait = 5 * time.Second
)

type Env struct {
	Client  *http.Client
	Backend *Backend
	FS      afero.Fs

	routes    []route
	bus       *events.Bus
	events    *eventRecorder
	server    *server.Server
	resources *generation.Resources
}

type route struct {
	match  func(string) bool
	port   int
	scheme string
}

type Option func(afero.Fs) error

func WithFile(path, content string) Option {
	return func(fs afero.Fs) error {
		return afero.WriteFile(fs, path, []byte(content), os.ModePerm)
	}
}

// New starts the proxy for cfg on an in-memory filesystem. A From without a
// port gets a fresh one; an explicit port lets several mappings share a listener.
func New(t *testing.T, backend *Backend, cfg *config.UncorsConfig, opts ...Option) *Env {
	t.Helper()

	env := &Env{
		Backend: backend,
		FS:      afero.NewMemMapFs(),
	}

	for _, opt := range opts {
		require.NoError(t, opt(env.FS))
	}

	for i := range cfg.Mappings {
		from := &cfg.Mappings[i].From
		require.NotEmpty(t, from.Hostname, "mapping From host must be a named host, not empty")

		if from.Port == "" {
			from.Port = strconv.Itoa(testutils.GetFreePort(t))
		}

		port, err := strconv.Atoi(from.Port)
		require.NoError(t, err)

		env.routes = append(env.routes, route{
			match:  matchHost(from.Hostname),
			port:   port,
			scheme: from.Scheme,
		})
	}

	caDir, err := certs.Dir()
	require.NoError(t, err)

	certPath, keyPath, err := certs.Generate(env.FS, caDir, caValidityDays)
	require.NoError(t, err)

	caCert, _, err := certs.Load(env.FS, certPath, keyPath)
	require.NoError(t, err)

	pool := x509.NewCertPool()
	pool.AddCert(caCert)

	env.Client = &http.Client{
		Transport: &http.Transport{
			DialContext: Dial,
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS13,
				RootCAs:    pool,
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	env.bus = events.NewBus()
	env.events = recordEvents(env.bus.Subscribe(eventsBuffer))
	env.server = server.New(certs.NewManager(env.FS, env.bus), env.bus)
	env.resources = generation.NewResources()

	loaded := env.load(t, cfg)
	require.NoError(t, env.apply(t, loaded, events.ServerStarted{Mappings: loaded.Mappings}))

	// Shutting down closes the generation, which flushes HAR files; cleanups
	// run in reverse order, so this happens before temp dirs are removed.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), proxyShutdownWait)
		defer cancel()

		assert.NoError(t, env.server.Shutdown(ctx))
		env.server.Wait()
		env.bus.Close()
		<-env.events.done
	})

	return env
}

func Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}

	return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(config.ListenAddress(), port))
}

func (e *Env) Restart(t *testing.T, cfg *config.UncorsConfig) {
	t.Helper()

	require.NoError(t, e.TryRestart(t, cfg))
}

func (e *Env) TryRestart(t *testing.T, cfg *config.UncorsConfig) error {
	t.Helper()

	loaded := e.load(t, cfg)

	return e.apply(t, loaded, events.ServerRestarted{Mappings: loaded.Mappings})
}

func (e *Env) Shutdown(t *testing.T) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), proxyShutdownWait)
	defer cancel()

	require.NoError(t, e.server.Shutdown(ctx))
}

func (e *Env) URL(host, path string) string {
	matched := e.routeFor(host)
	authority := net.JoinHostPort(host, strconv.Itoa(matched.port))

	return testutils.JoinPath(matched.scheme+"://"+authority, path)
}

func (e *Env) RawURL(host, pathAndQuery string) string {
	return strings.TrimSuffix(e.URL(host, "/"), "/") + pathAndQuery
}

func (e *Env) PortFor(host string) int {
	return e.routeFor(host).port
}

func (e *Env) apply(t *testing.T, loaded *config.UncorsConfig, applied events.Event) error {
	t.Helper()

	next, err := generation.NewGeneration(
		generation.WithFs(e.FS),
		generation.WithPublisher(e.bus),
		generation.WithResources(e.resources),
		generation.WithUncorsConfig(loaded),
	)
	if err != nil {
		return err
	}

	return e.server.Apply(t.Context(), next, applied)
}

func (e *Env) routeFor(host string) route {
	for _, r := range e.routes {
		if r.match(host) {
			return r
		}
	}

	panic("integration: no mapping registered for host " + host)
}

func (e *Env) load(t *testing.T, cfg *config.UncorsConfig) *config.UncorsConfig {
	t.Helper()

	require.NoError(t, afero.WriteFile(e.FS, configPath, marshalConfig(t, cfg), configFilePerm))

	loaded, err := new(config.NewManager(
		config.WithFs(e.FS),
		config.WithConfigPath(configPath),
		config.WithRequiredConfig(true),
	)).Load()
	require.NoError(t, err)

	return loaded
}

// Scripts are trimmed: yaml.v3 emits a leading newline as a "|4" block scalar
// that does not parse back.
func marshalConfig(t *testing.T, cfg *config.UncorsConfig) []byte {
	t.Helper()

	normalized := *cfg
	normalized.Mappings = make(config.Mappings, 0, len(cfg.Mappings))

	for _, mapping := range cfg.Mappings {
		mapping.Scripts = slices.Clone(mapping.Scripts)
		for i := range mapping.Scripts {
			if inline, ok := mapping.Scripts[i].Script.(config.InlineScript); ok {
				mapping.Scripts[i].Script = config.InlineScript(strings.TrimSpace(string(inline)))
			}
		}

		normalized.Mappings = append(normalized.Mappings, mapping)
	}

	data, err := yaml.Marshal(&normalized)
	require.NoError(t, err)

	return data
}

func matchHost(pattern string) func(string) bool {
	labels := strings.Split(pattern, ".")
	for i, label := range labels {
		if strings.ContainsAny(label, "{*") {
			labels[i] = "[^.]+"
		} else {
			labels[i] = regexp.QuoteMeta(label)
		}
	}

	return regexp.MustCompile("(?i)^" + strings.Join(labels, `\.`) + "$").MatchString
}
