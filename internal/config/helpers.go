package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/evg4b/uncors/pkg/urlt"
)

var (
	ErrNoToPair   = errors.New("`to` values are not set for every `from`")
	ErrNoFromPair = errors.New("`from` values are not set for every `to`")
)

func ToMappings(from, to []string) (Mappings, error) {
	if len(from) > len(to) {
		return nil, ErrNoToPair
	}

	if len(to) > len(from) {
		return nil, ErrNoFromPair
	}

	mappings := make(Mappings, 0, len(from))

	for index, key := range from {
		toHost, err := urlt.ParseHost(to[index])
		if err != nil {
			return nil, fmt.Errorf("invalid `to` value %q: %w", to[index], err)
		}

		fromHost, err := urlt.ParseHost(key)
		if err != nil {
			return nil, fmt.Errorf("invalid `from` value %q: %w", key, err)
		}

		mappings = append(mappings, Mapping{
			From: *fromHost,
			To:   *toHost,
		})
	}

	return mappings, nil
}

func sameSource(left, right urlt.Host) bool {
	left = normalizeHost(left)
	right = normalizeHost(right)

	return strings.EqualFold(left.Scheme, right.Scheme) &&
		strings.EqualFold(left.Hostname, right.Hostname) &&
		left.Port == right.Port
}

const (
	httpScheme  = "http"
	httpsScheme = "https"
)

func NormalizeMappings(mappings Mappings) Mappings {
	processedMappings := make(Mappings, 0, len(mappings))

	for _, mapping := range mappings {
		mapping.From = normalizeHost(mapping.From)
		processedMappings = append(processedMappings, mapping)
	}

	return processedMappings
}

func normalizeHost(host urlt.Host) urlt.Host {
	if host.Scheme == "" {
		host.Scheme = httpScheme
	}

	if host.Port != "" {
		port, err := strconv.Atoi(host.Port)
		if err == nil && isDefaultPort(host.Scheme, port) {
			host.Port = ""
		}
	}

	return host
}

func isDefaultPort(scheme string, port int) bool {
	return strings.EqualFold(httpScheme, scheme) && port == defaultHTTPPort ||
		strings.EqualFold(httpsScheme, scheme) && port == defaultHTTPSPort
}
