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
		template: buildTargetTemplate(target, sourceKeys),
		scheme:   extractScheme(target),
	}, nil
}

func (r *Replacer) Replace(source string) (string, error) {
	scheme, host, path := splitURL(source)

	match := r.regexp.FindStringSubmatchIndex(host)
	if match == nil || strings.Contains(path, "\n") {
		return "", fmt.Errorf("url '%s' %w", source, ErrURLNotMatched)
	}

	if scheme != "" && r.scheme != "" {
		scheme = r.scheme + "://"
	}

	target := make([]byte, 0, len(host)+len(r.template))
	target = r.regexp.ExpandString(target, r.template, host, match)

	return scheme + string(target) + path, nil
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

func isSecure(scheme string) bool {
	return strings.EqualFold(scheme, "https")
}
