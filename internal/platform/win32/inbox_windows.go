package win32

import "sync"

// uiInbox carries values from other threads to the UI thread: push posts
// msg, whose handler takes them.
type uiInbox[T any] struct {
	hwnd uintptr // the message-only window
	msg  uint32

	mu     sync.Mutex
	items  []T
	posted bool // a msg is in the queue
	closed bool // Run returned: what comes is dropped
}

// push reports whether v was taken: not after close.
func (q *uiInbox[T]) push(v T) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false
	}
	q.items = append(q.items, v)
	if !q.posted {
		q.posted = postMessage(q.hwnd, q.msg, 0, 0)
	}
	return true
}

func (q *uiInbox[T]) take() []T {
	q.mu.Lock()
	defer q.mu.Unlock()
	items := q.items
	q.items, q.posted = nil, false
	return items
}

func (q *uiInbox[T]) isClosed() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.closed
}

func (q *uiInbox[T]) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed, q.items = true, nil
}
