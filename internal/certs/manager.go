package certs

import (
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"

	"github.com/evg4b/uncors/internal/events"
	"github.com/spf13/afero"
	"golang.org/x/sync/singleflight"
)

// Manager loads the CA on the first TLS handshake and signs a certificate
// for every host name once.
type Manager struct {
	fs        afero.Fs
	publisher events.Publisher
	hosts     atomic.Pointer[hostMatcher]
	issuing   singleflight.Group

	// Guards everything below; ensureCA and loadCA run under it.
	mu     sync.Mutex
	caCert *x509.Certificate
	caKey  *rsa.PrivateKey
	cache  map[string]*tls.Certificate

	// Each failure is shown once: a browser retries the handshake many times.
	caReported bool
	reported   map[string]bool
}

const (
	maxCachedCertificates = 256
	maxReportedHosts      = 256
)

func NewManager(fs afero.Fs, publisher events.Publisher) *Manager {
	return &Manager{
		fs:        fs,
		publisher: publisher,
		cache:     make(map[string]*tls.Certificate),
		reported:  make(map[string]bool),
	}
}

func (m *Manager) SetHosts(hosts []string) {
	matcher := newHostMatcher(hosts)
	m.hosts.Store(matcher)

	m.mu.Lock()
	defer m.mu.Unlock()

	for host := range m.cache {
		if !matcher.match(host) {
			delete(m.cache, host)
		}
	}

	clear(m.reported)
}

func (m *Manager) GetCertificate(clientHello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	host, ok := extractServerHost(clientHello)
	if !ok {
		return nil, ErrNoSNIProvided
	}

	if !m.hosts.Load().match(host) {
		err := fmt.Errorf("%w: %s", ErrHostNotMapped, host)
		m.reportOnce(host, err)

		return nil, err
	}

	err := m.ensureCA()
	if err != nil {
		return nil, fmt.Errorf("failed to load CA certificate: %w", err)
	}

	cert, err := m.certificateForHost(host)
	if err != nil {
		return nil, fmt.Errorf("failed to get certificate for %s: %w", host, err)
	}

	return cert, nil
}

func (m *Manager) ensureCA() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.caCert != nil {
		return nil
	}

	err := m.loadCA()
	if err != nil {
		if !m.caReported {
			m.caReported = true
			m.publisher.Publish(events.Notice{
				Level: events.NoticeError,
				Text:  "TLS: " + err.Error(),
			})
		}

		return err
	}

	return nil
}

func (m *Manager) loadCA() error {
	caCert, caKey, err := LoadDefault(m.fs)
	if err != nil {
		return fmt.Errorf("failed to load CA certificate for auto-generation: %w", err)
	}

	err = CheckExpiration(caCert)
	if errors.Is(err, ErrCACertExpiringSoon) {
		m.publisher.Publish(events.Notice{
			Level: events.NoticeWarning,
			Text:  "TLS: " + err.Error(),
		})
	} else if err != nil {
		return fmt.Errorf("CA certificate validation failed: %w", err)
	}

	m.caCert, m.caKey = caCert, caKey

	return nil
}

func (m *Manager) certificateForHost(host string) (*tls.Certificate, error) {
	if cert, ok := m.cached(host); ok {
		return cert, nil
	}

	result, err, _ := m.issuing.Do(host, func() (any, error) {
		if cert, ok := m.cached(host); ok {
			return cert, nil
		}

		return m.generate(host)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to issue certificate for %q: %w", host, err)
	}

	cert, _ := result.(*tls.Certificate)

	return cert, nil
}

func (m *Manager) cached(host string) (*tls.Certificate, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cert, ok := m.cache[host]

	return cert, ok
}

func (m *Manager) generate(host string) (*tls.Certificate, error) {
	m.mu.Lock()
	caCert, caKey := m.caCert, m.caKey
	m.mu.Unlock()

	cert, err := issueHostCertificate(caCert, caKey, host)
	if err != nil {
		err = fmt.Errorf("failed to generate certificate for %s: %w", host, err)
		m.reportOnce(host, err)

		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.cache) >= maxCachedCertificates {
		for cachedHost := range m.cache {
			delete(m.cache, cachedHost)

			break
		}
	}

	m.cache[host] = cert

	return cert, nil
}

func (m *Manager) reportOnce(host string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.reported[host] || len(m.reported) >= maxReportedHosts {
		return
	}

	m.reported[host] = true
	m.publisher.Publish(events.Notice{
		Level: events.NoticeError,
		Text:  "TLS: " + err.Error(),
	})
}

// Without SNI the local address the client connected to is used.
func extractServerHost(clientHello *tls.ClientHelloInfo) (string, bool) {
	if clientHello.ServerName != "" {
		return clientHello.ServerName, true
	}

	if clientHello.Conn == nil || clientHello.Conn.LocalAddr() == nil {
		return "", false
	}

	host, _, err := net.SplitHostPort(clientHello.Conn.LocalAddr().String())
	if err != nil {
		return "", false
	}

	if host == "" || host == "0.0.0.0" || host == "::" {
		return "", false
	}

	return host, true
}
