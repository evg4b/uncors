package contracts

import (
	"net/http"
	"net/url"
)

type RequestData struct {
	Method    string
	URL       *url.URL
	Header    http.Header
	Code      int
	Cancelled bool
}

type Request = http.Request

//go:generate go tool minimock -g -i github.com/evg4b/uncors/internal/contracts.Handler -o ../../testing/mocks/handler_mock.go -n HandlerMock -p mocks
type Handler interface {
	ServeHTTP(writer ResponseWriter, request *Request) error
}

type Next func(writer ResponseWriter, request *Request) error

type Middleware interface {
	ServeHTTP(writer ResponseWriter, request *Request, next Next) error
}
