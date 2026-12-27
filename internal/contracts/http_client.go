package contracts

import "net/http"

//go:generate go tool minimock -g -i github.com/evg4b/uncors/internal/contracts.HTTPClient -o ../../testing/mocks/http_client_mock.go -n HTTPClientMock -p mocks
type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}
