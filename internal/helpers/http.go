package helpers

import "net/http"

func NormalizeRequest(request *http.Request) {
	request.URL.Host = request.Host

	if request.TLS != nil {
		request.URL.Scheme = "https"
	} else {
		request.URL.Scheme = "http"
	}
}

func BodyAllowed(code int) bool {
	return code >= http.StatusOK && code != http.StatusNoContent && code != http.StatusNotModified
}

func NormalizeStatusCode(code int) int {
	if code == 0 {
		return http.StatusOK
	}

	return code
}
