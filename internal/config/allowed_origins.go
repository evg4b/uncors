package config

import (
	"errors"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

type AllowedOrigins []string

func (o AllowedOrigins) Allows(origin string) bool {
	if len(o) == 0 || origin == "" {
		return true
	}

	for _, pattern := range o {
		if matched, _ := doublestar.Match(pattern, origin); matched {
			return true
		}
	}

	return false
}

func (o AllowedOrigins) Validate(field string) error {
	errs := make([]error, 0, len(o))

	for i, pattern := range o {
		errs = append(errs, validateOriginPattern(joinPath(field, index(i)), pattern))
	}

	return errors.Join(errs...)
}

func validateOriginPattern(field, pattern string) error {
	switch {
	case pattern == "":
		return &ValidationError{field + " must not be empty"}
	case !doublestar.ValidatePattern(pattern):
		return &ValidationError{field + " is not a valid glob pattern"}
	case strings.HasSuffix(pattern, "/"):
		return &ValidationError{field + " must not end with a slash: an origin has no path"}
	}

	return nil
}
