package mock

import "time"

type HandlerOption = func(*Handler)

func WithAfter(after func(duration time.Duration) <-chan time.Time) HandlerOption {
	return func(h *Handler) {
		h.after = after
	}
}
