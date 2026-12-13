package har

type MiddlewareOption = func(*Middleware)

func WithCaptureSecureHeaders(capture bool) MiddlewareOption {
	return func(m *Middleware) {
		m.captureSecureHeaders = capture
	}
}
