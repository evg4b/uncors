package config

import (
	"context"
	"errors"

	"github.com/evg4b/uncors/internal/helpers"
	"github.com/spf13/afero"
)

type Loader struct {
	fs             afero.Fs
	proxy          string
	mappings       Mappings
	watcher        *Watcher
	configPath     string
	requaredConfig bool
}

func NewLoader(options ...LoaderOption) *Loader {
	loader := &Loader{}
	helpers.ApplyOptions(loader, options)
	return loader
}

func (l *Loader) Load() (*UncorsConfig, error) {
	cfg := defaultConfig()

	if len(l.configPath) > 0 {
		// TODO: Implement optional reading
		if err := readYAMLFile(l.fs, cfg, l.configPath); err != nil {
			return nil, err
		}
	}

	if err := l.applyOverrides(cfg); err != nil {
		return nil, err
	}

	cfg.Mappings = NormalizeMappings(cfg.Mappings)

	if err := cfg.Validate(l.fs); err != nil {
		return nil, err
	}

	return cfg, nil
}

var ErrNoConfigSpecified = errors.New("No config specified")

func (l *Loader) Watch(ctx context.Context, onChange func(), onError func(error)) error {
	if len(l.configPath) < 1 {
		return ErrNoConfigSpecified
	}

	l.watcher = NewWatcher(l.configPath)

	return l.watcher.Watch(ctx, onChange, onError)

}

func (l *Loader) applyOverrides(cfg *UncorsConfig) (err error) {
	if len(l.proxy) > 0 {
		cfg.Proxy = l.proxy
	}

	if len(l.mappings) > 0 {
		cfg.Mappings, err = owwerideMappings(cfg.Mappings, l.mappings)
		if err != nil {
			return err
		}
	}

	return nil
}

func (l *Loader) Close() error {
	if l.watcher != nil {
		return l.watcher.Close()
	}

	return nil
}

func owwerideMappings(source, target Mappings) (Mappings, error) {
	// TODO: Implament owvveride
	return source, nil
}
