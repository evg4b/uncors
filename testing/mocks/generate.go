package mocks

//go:generate go tool minimock -g -i github.com/evg4b/uncors/internal/contracts.Cache -o cache_mock.go -n CacheMock -p mocks
//go:generate go tool minimock -g -i github.com/evg4b/uncors/internal/contracts.CertsManager -o certs_manager_mock.go -n CertsManagerMock -p mocks
//go:generate go tool minimock -g -i io.Closer -o closer_mock.go -n CloserMock -p mocks
//go:generate go tool minimock -g -i github.com/evg4b/uncors/internal/contracts.Handler -o handler_mock.go -n HandlerMock -p mocks
//go:generate go tool minimock -g -i github.com/evg4b/uncors/internal/contracts.HTTPClient -o http_client_mock.go -n HTTPClientMock -p mocks
