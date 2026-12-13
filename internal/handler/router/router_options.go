package router

import (
	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/urlreplacer"
)

type Option = func(*Router)

func WithFactory(factory Factory) Option {
	return func(r *Router) {
		r.factory = factory
	}
}

func WithCacheMiddlewareFactory(factory CacheMiddlewareFactory) Option {
	return func(r *Router) {
		r.cacheMiddlewareFactory = factory
	}
}

func WithURLReplacerFactory(replacers urlreplacer.ReplacerFactory) Option {
	return func(r *Router) {
		r.replacers = replacers
	}
}

func WithDefaultHandler(handler contracts.Handler) Option {
	return func(r *Router) {
		r.defaultHandler = handler
	}
}
