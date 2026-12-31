package options_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/evg4b/uncors/internal/handler/options"
	"github.com/evg4b/uncors/internal/headers"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/server"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/evg4b/uncors/testing/mocks"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMiddleware(t *testing.T) {
	testAllowedHeaders := "Content-Type, Authorization"

	t.Run("for OPTIONS request", func(t *testing.T) {
		mockedNextHandler := mocks.FailNowHandlerMock(t)

		defaultControlAllowOrigin := []string{"*"}
		defaultControlAllowMethods := []string{
			"GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS",
		}
		defaultControlAllowCredentials := []string{"true"}
		defaultControlAllowHeaders := []string{"*"}
		defaultControlMaxAge := []string{"86400"}
		defaultControlExposeHeaders := []string{"*"}

		defaultCORSHeaders := http.Header{
			headers.AccessControlAllowOrigin:      defaultControlAllowOrigin,
			headers.AccessControlAllowCredentials: defaultControlAllowCredentials,
			headers.AccessControlAllowHeaders:     defaultControlAllowHeaders,
			headers.AccessControlAllowMethods:     defaultControlAllowMethods,
			headers.AccessControlMaxAge:           defaultControlMaxAge,
			headers.AccessControlExposeHeaders:    defaultControlExposeHeaders,
		}

		type args struct {
			headers        map[string]string
			code           int
			requestHeaders http.Header
		}

		type expected struct {
			headers http.Header
			code    int
		}

		cases := []struct {
			name     string
			args     args
			expected expected
		}{
			{
				name: "default",
				args: args{},
				expected: expected{
					headers: defaultCORSHeaders,
					code:    http.StatusOK,
				},
			},
			{
				name: "with requested headers",
				args: args{
					requestHeaders: http.Header{
						headers.AccessControlRequestHeaders: []string{testAllowedHeaders},
					},
				},
				expected: expected{
					headers: http.Header{
						headers.AccessControlAllowOrigin:      defaultControlAllowOrigin,
						headers.AccessControlAllowCredentials: defaultControlAllowCredentials,
						headers.AccessControlAllowHeaders:     []string{testAllowedHeaders},
						headers.AccessControlAllowMethods:     defaultControlAllowMethods,
						headers.AccessControlMaxAge:           defaultControlMaxAge,
						headers.AccessControlExposeHeaders:    defaultControlExposeHeaders,
						headers.Vary:                          []string{headers.AccessControlRequestHeaders},
					},
					code: http.StatusOK,
				},
			},
			{
				name: "with requested method",
				args: args{
					requestHeaders: http.Header{
						headers.AccessControlRequestMethod: []string{"POST"},
					},
				},
				expected: expected{
					headers: http.Header{
						headers.AccessControlAllowOrigin:      defaultControlAllowOrigin,
						headers.AccessControlAllowCredentials: defaultControlAllowCredentials,
						headers.AccessControlAllowHeaders:     defaultControlAllowHeaders,
						headers.AccessControlAllowMethods:     []string{"POST"},
						headers.AccessControlMaxAge:           defaultControlMaxAge,
						headers.AccessControlExposeHeaders:    defaultControlExposeHeaders,
						headers.Vary:                          []string{headers.AccessControlRequestMethod},
					},
					code: http.StatusOK,
				},
			},
			{
				name: "with requested headers and method",
				args: args{
					requestHeaders: http.Header{
						headers.AccessControlRequestHeaders: []string{testAllowedHeaders},
						headers.AccessControlRequestMethod:  []string{"PUT"},
					},
				},
				expected: expected{
					headers: http.Header{
						headers.AccessControlAllowOrigin:      defaultControlAllowOrigin,
						headers.AccessControlAllowCredentials: defaultControlAllowCredentials,
						headers.AccessControlAllowHeaders:     []string{testAllowedHeaders},
						headers.AccessControlAllowMethods:     []string{"PUT"},
						headers.AccessControlMaxAge:           defaultControlMaxAge,
						headers.AccessControlExposeHeaders:    defaultControlExposeHeaders,
						headers.Vary: []string{
							headers.AccessControlRequestMethod,
							headers.AccessControlRequestHeaders,
						},
					},
					code: http.StatusOK,
				},
			},
			{
				name: "custom headers",
				args: args{
					headers: map[string]string{
						headers.AcceptLanguage: "en",
					},
				},
				expected: expected{
					headers: http.Header{
						headers.AccessControlAllowOrigin:      defaultControlAllowOrigin,
						headers.AccessControlAllowCredentials: defaultControlAllowCredentials,
						headers.AccessControlAllowHeaders:     defaultControlAllowHeaders,
						headers.AccessControlAllowMethods:     defaultControlAllowMethods,
						headers.AccessControlMaxAge:           defaultControlMaxAge,
						headers.AccessControlExposeHeaders:    defaultControlExposeHeaders,
						headers.AcceptLanguage:                []string{"en"},
					},
					code: http.StatusOK,
				},
			},
			{
				name: "custom headers with override",
				args: args{
					headers: map[string]string{
						headers.AcceptLanguage:           "en",
						headers.AccessControlAllowOrigin: hosts.Example.HTTPS().String(),
					},
				},
				expected: expected{
					headers: http.Header{
						headers.AccessControlAllowOrigin:      []string{hosts.Example.HTTPS().String()},
						headers.AccessControlAllowCredentials: defaultControlAllowCredentials,
						headers.AccessControlAllowHeaders:     defaultControlAllowHeaders,
						headers.AccessControlAllowMethods:     defaultControlAllowMethods,
						headers.AccessControlMaxAge:           defaultControlMaxAge,
						headers.AccessControlExposeHeaders:    defaultControlExposeHeaders,
						headers.AcceptLanguage:                []string{"en"},
					},
					code: http.StatusOK,
				},
			},
			{
				name: "custom code",
				args: args{
					code: http.StatusInternalServerError,
				},
				expected: expected{
					headers: defaultCORSHeaders,
					code:    http.StatusInternalServerError,
				},
			},
		}

		for _, testCase := range cases {
			t.Run(testCase.name, func(t *testing.T) {
				middleware := new(options.NewMiddleware(
					options.WithHeaders(testCase.args.headers),
					options.WithCode(testCase.args.code),
				))

				recorder := httptest.NewRecorder()

				request := httptest.NewRequestWithContext(t.Context(), http.MethodOptions, "/", nil)
				if testCase.args.requestHeaders != nil {
					request.Header = testCase.args.requestHeaders
				}

				err := infra.Wrap(middleware, mockedNextHandler).
					ServeHTTP(server.NewResponseRecorder(recorder), request)
				require.NoError(t, err)

				assert.Equal(t, testCase.expected.code, recorder.Code)
				assert.Equal(t, testCase.expected.headers, recorder.Header())
			})
		}
	})

	t.Run("for OPTIONS request with origin", func(t *testing.T) {
		mockedNextHandler := mocks.FailNowHandlerMock(t)

		testOrigin := hosts.Example.HTTPS().String()
		middleware := new(options.NewMiddleware())

		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodOptions, "/", nil)
		request.Header.Set(headers.Origin, testOrigin)

		err := infra.Wrap(middleware, mockedNextHandler).
			ServeHTTP(server.NewResponseRecorder(recorder), request)

		require.NoError(t, err)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, testOrigin, recorder.Header().Get(headers.AccessControlAllowOrigin))
		assert.Equal(t, "true", recorder.Header().Get(headers.AccessControlAllowCredentials))
		assert.Equal(t, "*", recorder.Header().Get(headers.AccessControlAllowHeaders))

		expectedMethods := "GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS"
		assert.Equal(t, expectedMethods, recorder.Header().Get(headers.AccessControlAllowMethods))
		assert.Equal(t, "86400", recorder.Header().Get(headers.AccessControlMaxAge))
		assert.Equal(t, "*", recorder.Header().Get(headers.AccessControlExposeHeaders))
		assert.Equal(t, []string{headers.Origin}, recorder.Header().Values(headers.Vary))
	})

	t.Run("for OPTIONS request with a rejected origin", func(t *testing.T) {
		mockedNextHandler := mocks.FailNowHandlerMock(t)

		middleware := new(options.NewMiddleware(
			options.WithHeaders(map[string]string{"X-Custom": "value"}),
			options.WithCode(http.StatusNoContent),
		))

		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodOptions, "/", nil)
		request.Header.Set(headers.Origin, "http://attacker.test")

		err := infra.Wrap(middleware, mockedNextHandler).
			ServeHTTP(server.NewResponseRecorder(recorder), testutils.RejectOrigin(t, request))

		require.NoError(t, err)

		assert.Equal(t, http.StatusForbidden, recorder.Code)
		assert.Equal(t, http.Header{headers.Vary: []string{headers.Origin}}, recorder.Header())
	})

	t.Run("for OPTIONS request with empty origin", func(t *testing.T) {
		mockedNextHandler := mocks.FailNowHandlerMock(t)

		middleware := new(options.NewMiddleware())

		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodOptions, "/", nil)
		request.Header.Set(headers.Origin, "")

		err := infra.Wrap(middleware, mockedNextHandler).
			ServeHTTP(server.NewResponseRecorder(recorder), request)

		require.NoError(t, err)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, "*", recorder.Header().Get(headers.AccessControlAllowOrigin))
	})

	t.Run("for OPTIONS request with origin and requested headers", func(t *testing.T) {
		mockedNextHandler := mocks.FailNowHandlerMock(t)

		testOrigin := "https://api.example.com"
		testHeaders := "X-Custom-Header, X-Another-Header"
		middleware := new(options.NewMiddleware())

		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodOptions, "/", nil)
		request.Header.Set(headers.Origin, testOrigin)
		request.Header.Set(headers.AccessControlRequestHeaders, testHeaders)

		err := infra.Wrap(middleware, mockedNextHandler).
			ServeHTTP(server.NewResponseRecorder(recorder), request)

		require.NoError(t, err)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, testOrigin, recorder.Header().Get(headers.AccessControlAllowOrigin))
		assert.Equal(t, testHeaders, recorder.Header().Get(headers.AccessControlAllowHeaders))
	})

	t.Run("for OPTIONS request with all request headers", func(t *testing.T) {
		mockedNextHandler := mocks.FailNowHandlerMock(t)

		testOrigin := "https://test.example.com"
		testHeaders := "Content-Type, Authorization, X-Api-Key"
		testMethod := "DELETE"
		middleware := new(options.NewMiddleware())

		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodOptions, "/", nil)
		request.Header.Set(headers.Origin, testOrigin)
		request.Header.Set(headers.AccessControlRequestHeaders, testHeaders)
		request.Header.Set(headers.AccessControlRequestMethod, testMethod)

		err := infra.Wrap(middleware, mockedNextHandler).
			ServeHTTP(server.NewResponseRecorder(recorder), request)
		require.NoError(t, err)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, testOrigin, recorder.Header().Get(headers.AccessControlAllowOrigin))
		assert.Equal(t, testHeaders, recorder.Header().Get(headers.AccessControlAllowHeaders))
		assert.Equal(t, testMethod, recorder.Header().Get(headers.AccessControlAllowMethods))
		assert.Equal(t, "86400", recorder.Header().Get(headers.AccessControlMaxAge))
		assert.Equal(t, "*", recorder.Header().Get(headers.AccessControlExposeHeaders))
	})

	t.Run("for non-OPTIONS request should call next", func(t *testing.T) {
		cases := []string{
			http.MethodGet,
			http.MethodPost,
			http.MethodPut,
			http.MethodDelete,
			http.MethodPatch,
			http.MethodHead,
			http.MethodTrace,
			http.MethodConnect,
		}

		for _, method := range cases {
			t.Run(method, func(t *testing.T) {
				mockedNextHandler := mocks.NewHandlerMock(t)

				middleware := new(options.NewMiddleware())

				recorder := httptest.NewRecorder()
				response := server.NewResponseRecorder(recorder)
				request := httptest.NewRequestWithContext(t.Context(), method, "/", nil)

				mockedNextHandler.ServeHTTPMock.Expect(response, request).Return(nil)

				err := infra.Wrap(middleware, mockedNextHandler).
					ServeHTTP(response, request)
				require.NoError(t, err)

				assert.Equal(t, http.StatusOK, recorder.Code)
				assert.Empty(t, recorder.Header())
			})
		}
	})
}
