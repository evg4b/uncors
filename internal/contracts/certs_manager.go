package contracts

import "crypto/tls"

type CertsManager interface {
	GetCertificate(helloInfo *tls.ClientHelloInfo) (*tls.Certificate, error)
	SetHosts(hosts []string)
}
