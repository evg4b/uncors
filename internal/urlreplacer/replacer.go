package urlreplacer

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	ErrEmptySourceURL = errors.New("source url should not be empty")
	ErrEmptyTargetURL = errors.New("target url should not be empty")
)

var (
	ErrInvalidSourceURL   = errors.New("source host is invalid")
	ErrInvalidTargetURL   = errors.New("target host is invalid")
	ErrURLNotMatched      = errors.New("is not matched")
	ErrDuplicateSourceKey = errors.New("source url contains duplicate placeholder key")
	ErrURLHasPath         = errors.New("url must not have a path")
	ErrURLHasQuery        = errors.New("url must not have query parameters")
)

const schemeGroup = 1

type Replacer struct {
	regexp   *regexp.Regexp
	template string
	scheme   string
}

func NewReplacer(source, target string) (*Replacer, error) {
	if len(source) < 1 {
		return nil, ErrEmptySourceURL
	}

	if len(target) < 1 {
		return nil, ErrEmptyTargetURL
	}

	sourceKeys := extractKeys(source)
	if dup, isDup := hasDuplicateKeys(sourceKeys); isDup {
		return nil, fmt.Errorf("%w: {%s}", ErrDuplicateSourceKey, dup)
	}

	err := validateRawURL(source)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidSourceURL, err)
	}

	err = validateRawURL(target)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidTargetURL, err)
	}

	compiled, err := wildCardToRegexp(source)
	if err != nil {
		return nil, err
	}

	return &Replacer{
		regexp:   compiled,
		template: wildCardToReplacePattern(target, sourceKeys),
		scheme:   extractScheme(target),
	}, nil
}

func (r *Replacer) Replace(source string) (string, error) {
	match := r.regexp.FindStringSubmatchIndex(source)
	if match == nil {
		return "", fmt.Errorf("url '%s' %w", source, ErrURLNotMatched)
	}

	result := make([]byte, 0, len(source)+len(r.template))

	if start, end := match[2*schemeGroup], match[2*schemeGroup+1]; start >= 0 {
		if r.scheme != "" {
			result = append(result, r.scheme+"://"...)
		} else {
			result = append(result, source[start:end]...)
		}
	}

	return string(r.regexp.ExpandString(result, r.template, source, match)), nil
}

func (r *Replacer) ReplaceSoft(source string) string {
	replaced, err := r.Replace(source)
	if err == nil {
		return replaced
	}

	return source
}

func (r *Replacer) IsTargetSecure() bool {
	if r.scheme != "" {
		return isSecure(r.scheme)
	}

	return false
}

func (r *Replacer) IsMatched(source string) bool {
	return r.regexp.MatchString(source)
}

func isSecure(scheme string) bool {
	return strings.EqualFold(scheme, "https")
}
