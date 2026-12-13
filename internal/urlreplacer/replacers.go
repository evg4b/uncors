package urlreplacer

import (
	"context"
	"errors"
)

var ErrNoReplacers = errors.New("no url replacers for the request")

// Replacers convert URLs between the two sides of a mapping: Target from the
// local side to the upstream, Source back from the upstream.
type Replacers struct {
	Target   *Replacer
	Source   *Replacer
	Upstream string
}

func NewReplacers(local, upstream string) (*Replacers, error) {
	targetReplacer, err := NewReplacer(local, upstream)
	if err != nil {
		return nil, err
	}

	sourceReplacer, err := NewReplacer(upstream, local)
	if err != nil {
		return nil, err
	}

	return &Replacers{
		Target:   targetReplacer,
		Source:   sourceReplacer,
		Upstream: upstream,
	}, nil
}

type contextKey struct{}

func WithReplacers(ctx context.Context, replacers *Replacers) context.Context {
	return context.WithValue(ctx, contextKey{}, replacers)
}

func FromContext(ctx context.Context) (*Replacers, error) {
	replacers, ok := ctx.Value(contextKey{}).(*Replacers)
	if !ok {
		return nil, ErrNoReplacers
	}

	return replacers, nil
}
