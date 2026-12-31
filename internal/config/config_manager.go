package config

import (
	"context"
	"errors"

	"github.com/evg4b/uncors/internal/helpers"
	"github.com/spf13/afero"
)

type Manager struct {
	fs             afero.Fs
	proxy          string
	mappings       Mappings
	watcher        *Watcher
	configPath     string
	requaredConfig bool
}

func NewManager(options ...ManagerOption) *Manager {
	manager := &Manager{}
	helpers.ApplyOptions(manager, options)
	return manager
}

func (l *Manager) Load() (*UncorsConfig, error) {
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

func (l *Manager) Watch(ctx context.Context, onChange func(), onError func(error)) error {
	if len(l.configPath) < 1 {
		return ErrNoConfigSpecified
	}

	l.watcher = NewWatcher(l.configPath)

	return l.watcher.Watch(ctx, onChange, onError)

}

func (l *Manager) applyOverrides(cfg *UncorsConfig) (err error) {
	if len(l.proxy) > 0 {
		cfg.Proxy = l.proxy
	}

	owwerideMappings(cfg.Mappings, l.mappings)

	return nil
}

func (l *Manager) Close() error {
	if l.watcher != nil {
		return l.watcher.Close()
	}

	return nil
}

func owwerideMappings(sources, targets Mappings) {
	for _, t := range targets {
		for _, s := range sources {
			if sameSource(s.From, t.From) {
				s.To = t.To
				break
			}
		}

		sources = append(sources, t)
	}
}
