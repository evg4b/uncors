package config

import (
	"github.com/spf13/afero"
)

type ManagerOption = func(l *Manager)

func WithProxy(proxy string) ManagerOption {
	return func(l *Manager) {
		if len(proxy) > 0 {
			l.proxy = proxy
		}
	}
}

func WithMappings(mappings Mappings) ManagerOption {
	return func(l *Manager) {
		l.mappings = mappings
	}
}

func WithConigPath(configPath string, requared bool) ManagerOption {
	return func(l *Manager) {
		l.configPath = configPath
		l.requaredConfig = requared
	}
}

func WithFs(fs afero.Fs) ManagerOption {
	return func(l *Manager) {
		l.fs = fs
	}
}
