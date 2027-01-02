package events

import (
	"sync"
)

type Bus struct {
	mu          sync.RWMutex
	closed      bool
	subscribers map[*Subscription]struct{}
}

func NewBus() *Bus {
	return &Bus{
		subscribers: map[*Subscription]struct{}{},
	}
}

func (b *Bus) Publish(event Event) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	for subscription := range b.subscribers {
		subscription.deliver(event)
	}
}

func (b *Bus) Subscribe(buffer int) *Subscription {
	subscription := &Subscription{
		bus:      b,
		events:   make(chan Event),
		wake:     make(chan struct{}, 1),
		done:     make(chan struct{}),
		limit:    buffer,
		admitted: map[uint64]struct{}{},
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		close(subscription.events)

		return subscription
	}

	b.subscribers[subscription] = struct{}{}

	go subscription.pump()

	return subscription
}

func (b *Bus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return
	}

	b.closed = true

	for subscription := range b.subscribers {
		subscription.finish()
	}

	clear(b.subscribers)
}

func (b *Bus) unsubscribe(subscription *Subscription) {
	b.mu.Lock()
	defer b.mu.Unlock()

	delete(b.subscribers, subscription)
}
