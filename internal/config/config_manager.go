package config

import (
	"context"
	"slices"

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

	return helpers.ApplyOptions(manager, options)
}

func (l *Manager) Load() (*UncorsConfig, error) {
	cfg := defaultConfig()

	if path := l.resolvePath(); path != "" {
		err := readYAMLFile(l.fs, cfg, path)
		if err != nil {
			return nil, err
		}
	}

	l.applyOverrides(cfg)

	cfg.Mappings = NormalizeMappings(cfg.Mappings)

	err := cfg.Validate(l.fs)
	if err != nil {
		return nil, err
	}

	return cfg, nil
}

func (l *Manager) Watch(ctx context.Context, onChange func(), onError func(error)) error {
	l.watcher = NewWatcher(l.resolvePath())

	return l.watcher.Watch(ctx, onChange, onError)
}

func (l *Manager) Close() error {
	if l.watcher != nil {
		return l.watcher.Close()
	}

	return nil
}

func (l *Manager) resolvePath() string {
	if l.requaredConfig {
		return l.configPath
	}

	return findDefaultConfig(l.fs)
}

func (l *Manager) applyOverrides(cfg *UncorsConfig) {
	if l.proxy != "" {
		cfg.Proxy = l.proxy
	}

	cfg.Mappings = overrideMappings(cfg.Mappings, l.mappings)
}

func overrideMappings(mappings, overrides Mappings) Mappings {
	for _, override := range overrides {
		index := slices.IndexFunc(mappings, func(mapping Mapping) bool {
			return sameSource(mapping.From, override.From)
		})

		if index < 0 {
			mappings = append(mappings, override)
		} else {
			mappings[index].To = override.To
		}
	}

	return mappings
}
