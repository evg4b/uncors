package generation

import (
	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/events"
	"github.com/spf13/afero"
)

type Option = func(*Generation) error

func WithFs(fs afero.Fs) Option {
	return func(g *Generation) error {
		g.fs = fs

		return nil
	}
}

func WithPublisher(publisher events.Publisher) Option {
	return func(g *Generation) error {
		g.publisher = publisher

		return nil
	}
}

func WithVersion(version string) Option {
	return func(g *Generation) error {
		g.version = version

		return nil
	}
}

func WithResources(resources *Resources) Option {
	return func(g *Generation) error {
		g.resources = resources

		return nil
	}
}

func WithUncorsConfig(uncorsConfig *config.UncorsConfig) Option {
	return func(gen *Generation) error {
		gen.cacheConfig = &uncorsConfig.Config.Cache
		gen.proxyURL = uncorsConfig.Proxy

		targets, err := gen.build(uncorsConfig)
		if err != nil {
			return err
		}

		gen.targets = targets

		return nil
	}
}
