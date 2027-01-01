package mixjob

import "sync"

const subscriberBufferSize = 32

// EventStream provides thread-safe, replayable, non-blocking pub/sub fan-out for
// job lifecycle events. Milestone events append to history, incremental progress
// overwrites a single latestProgress snapshot for reconnecting subscribers, and
// terminal delivery evicts one stale buffered item if a slow subscriber is full.
type EventStream[T any] struct {
	mu             sync.Mutex
	history        []T
	latestProgress *T
	subs           map[chan T]struct{}
	finished       bool
	closed         bool
}

// NewEventStream constructs an empty open EventStream.
func NewEventStream[T any]() *EventStream[T] {
	return &EventStream[T]{
		subs: make(map[chan T]struct{}),
	}
}

// Emit appends a milestone event to history and broadcasts it without blocking.
func (s *EventStream[T]) Emit(ev T) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished || s.closed {
		return
	}
	s.history = append(s.history, ev)
	for ch := range s.subs {
		select {
		case ch <- ev:
		default:
			// Slow subscriber buffer full; drop frame rather than blocking producer.
		}
	}
}

// EmitProgress updates the latest progress snapshot and broadcasts it without
// growing milestone history.
func (s *EventStream[T]) EmitProgress(ev T) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished || s.closed {
		return
	}
	cp := ev
	s.latestProgress = &cp
	for ch := range s.subs {
		select {
		case ch <- ev:
		default:
			// Slow subscriber buffer full; drop incremental frame rather than blocking producer.
		}
	}
}

// Finish records a terminal event, clears latestProgress, delivers the terminal
// event to every live subscriber (evicting one stale queued frame if full), and
// deletes + closes every subscriber channel.
func (s *EventStream[T]) Finish(ev T) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished || s.closed {
		return
	}
	s.finished = true
	s.latestProgress = nil
	s.history = append(s.history, ev)
	for ch := range s.subs {
		select {
		case ch <- ev:
		default:
			// Guarantee terminal event delivery under backpressure by evicting one stale item.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- ev:
			default:
			}
		}
		delete(s.subs, ch)
		close(ch)
	}
}

// Subscribe returns a snapshot of milestone history (plus latestProgress when
// still active), a live event channel (nil when done), whether the stream has
// finished or closed, and an idempotent unsubscribe function safe to call
// concurrently with Finish or Close.
func (s *EventStream[T]) Subscribe() (history []T, ch <-chan T, done bool, unsubscribe func()) {
	s.mu.Lock()
	defer s.mu.Unlock()

	history = append([]T(nil), s.history...)
	if s.finished || s.closed {
		return history, nil, true, func() {}
	}
	if s.latestProgress != nil {
		history = append(history, *s.latestProgress)
	}
	sub := make(chan T, subscriberBufferSize)
	s.subs[sub] = struct{}{}

	var once sync.Once
	unsubscribe = func() {
		once.Do(func() {
			s.mu.Lock()
			if _, ok := s.subs[sub]; ok {
				delete(s.subs, sub)
				close(sub)
			}
			s.mu.Unlock()
		})
	}
	return history, sub, false, unsubscribe
}

// Close terminates the stream and deletes + closes all remaining subscriber channels.
func (s *EventStream[T]) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	for ch := range s.subs {
		delete(s.subs, ch)
		close(ch)
	}
}

// SubscriberCount reports the number of currently attached live subscribers.
func (s *EventStream[T]) SubscriberCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.subs)
}
