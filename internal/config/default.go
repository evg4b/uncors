package config

import (
	"net/http"
	"time"
)

const (
	defaultHTTPPort       = 80
	defaultHTTPSPort      = 443
	DefaultExpirationTime = 30 * time.Minute
	DefaultMaxSize        = 100 * 1024 * 1024
)

func defaultConfig() *UncorsConfig {
	return &UncorsConfig{
		Mappings: Mappings{},
		Config: AppConfig{
			Cache: CacheConfig{
				ExpirationTime: DefaultExpirationTime,
				MaxSize:        DefaultMaxSize,
				Methods:        []string{http.MethodGet},
			},
		},
		Interactive: true,
	}
}
