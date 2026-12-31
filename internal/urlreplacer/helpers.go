package urlreplacer

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/evg4b/uncors/pkg/urlt"
)

var (
	placeholderRegexp     = regexp.MustCompile(`\{([a-zA-Z][a-zA-Z0-9_]*)\}`)
	schemeRegexp          = regexp.MustCompile(`^(https?):`)
	errEmptyPort          = errors.New("empty port")
	errEmptyURL           = errors.New("url is empty")
	errWildcardNotAllowed = errors.New("use {key} placeholders instead of * wildcard")
	errURLHasPath         = errors.New("url must not have a path")
	errURLHasQuery        = errors.New("url must not have query parameters")
)

const labelPattern = `[^./:?#@]+`

func extractKeys(raw string) []string {
	matches := placeholderRegexp.FindAllStringSubmatch(raw, -1)

	keys := make([]string, len(matches))
	for i, m := range matches {
		keys[i] = strings.ToLower(m[1])
	}

	return keys
}

func hasDuplicateKeys(keys []string) (string, bool) {
	seen := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		if _, exists := seen[k]; exists {
			return k, true
		}

		seen[k] = struct{}{}
	}

	return "", false
}

func splitURL(rawURL string) (string, string, string) {
	scheme := ""

	for _, prefix := range []string{"http://", "https://", "//"} {
		if strings.HasPrefix(rawURL, prefix) {
			scheme = prefix

			break
		}
	}

	host := rawURL[len(scheme):]
	if i := strings.IndexAny(host, "/?"); i >= 0 {
		return scheme, host[:i], host[i:]
	}

	return scheme, host, ""
}

func rawHostPort(rawURL string) string {
	if i := strings.Index(rawURL, "://"); i >= 0 {
		rawURL = rawURL[i+3:]
	}

	rawURL = strings.TrimPrefix(rawURL, "//")

	if i := strings.IndexAny(rawURL, "/?#"); i >= 0 {
		rawURL = rawURL[:i]
	}

	return strings.ToLower(rawURL)
}

func rawHost(hostport string) (string, error) {
	if strings.HasPrefix(hostport, "[") {
		if i := strings.Index(hostport, "]"); i >= 0 {
			return hostport[:i+1], nil
		}
	}

	if before, after, ok := strings.CutLast(hostport, ":"); ok {
		if after == "" {
			return "", fmt.Errorf("failed to build url glob: port %q: %w", "//"+hostport, errEmptyPort)
		}

		return before, nil
	}

	return hostport, nil
}

func wildCardToRegexp(rawSource string) (*regexp.Regexp, error) {
	var result strings.Builder

	result.WriteString(`^(?P<_dot>\.)?`)

	hp := rawHostPort(rawSource)

	host, err := rawHost(hp)
	if err != nil {
		return nil, err
	}

	lastIndex := 0
	for _, match := range placeholderRegexp.FindAllStringIndex(host, -1) {
		result.WriteString(regexp.QuoteMeta(host[lastIndex:match[0]]))

		key := host[match[0]+1 : match[1]-1]
		fmt.Fprintf(&result, "(?P<%s>%s)", key, labelPattern)

		lastIndex = match[1]
	}

	result.WriteString(regexp.QuoteMeta(host[lastIndex:]))
	result.WriteString(`(?::\d+)?$`)

	compiled, err := regexp.Compile(result.String())
	if err != nil {
		return nil, fmt.Errorf("failed to build url glob: %w", err)
	}

	return compiled, nil
}

func buildTargetTemplate(rawTarget string, sourceKeys []string) string {
	hostPort := strings.ReplaceAll(rawHostPort(rawTarget), "$", "$$")
	template := placeholderRegexp.ReplaceAllStringFunc(hostPort, func(placeholder string) string {
		if slices.Contains(sourceKeys, strings.Trim(placeholder, "{}")) {
			return "$" + placeholder
		}

		return "$$" + placeholder
	})

	return "${_dot}" + template
}

func validateRawURL(rawURL string) error {
	if rawURL == "" {
		return errEmptyURL
	}

	if strings.Contains(rawURL, "*") {
		return errWildcardNotAllowed
	}

	normalized := placeholderRegexp.ReplaceAllString(rawURL, "x")

	if !strings.Contains(normalized, "://") && !strings.HasPrefix(normalized, "//") {
		normalized = "//" + normalized
	}

	parsed, err := urlt.Parse(normalized)
	if err != nil {
		return fmt.Errorf("invalid url: %w", err)
	}

	if parsed.Path != "" && parsed.Path != "/" {
		return errURLHasPath
	}

	if parsed.RawQuery != "" {
		return errURLHasQuery
	}

	return nil
}

func extractScheme(rawURL string) string {
	matches := schemeRegexp.FindStringSubmatch(rawURL)
	if len(matches) > 1 {
		return matches[1]
	}

	return ""
}
