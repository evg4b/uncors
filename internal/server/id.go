package server

import "sync/atomic"

type RequestID struct {
	atomic.Uint64
}

func (r *RequestID) GetNext() uint64 {
	return r.Add(1)
}
