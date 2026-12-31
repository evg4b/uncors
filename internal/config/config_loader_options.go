package config

import (
	"github.com/spf13/afero"
)

type LoaderOption = func(l *Loader)

func WithProxy(proxy string) LoaderOption {
	return func(l *Loader) {
		if len(proxy) > 0 {
			l.proxy = proxy
		}
	}
}

func WithMappings(mappings Mappings) LoaderOption {
	return func(l *Loader) {
		l.mappings = mappings
	}
}

func WithConigPath(configPath string, requared bool) LoaderOption {
	return func(l *Loader) {
		l.configPath = configPath
		l.requaredConfig = requared
	}
}

func WithFs(fs afero.Fs) LoaderOption {
	return func(l *Loader) {
		l.fs = fs
	}
}
