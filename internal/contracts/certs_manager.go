package contracts

import "crypto/tls"

//go:generate go tool minimock -g -i github.com/evg4b/uncors/internal/contracts.CertsManager -o ../../testing/mocks/certs_manager_mock.go -n CertsManagerMock -p mocks
type CertsManager interface {
	GetCertificate(helloInfo *tls.ClientHelloInfo) (*tls.Certificate, error)
	SetHosts(hosts []string)
}
