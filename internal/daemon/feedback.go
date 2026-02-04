package daemon

import (
	"sync"
)

// FeedbackPriority defines the priority level of feedback
type FeedbackPriority int

const (
	PriorityLow    FeedbackPriority = iota // Style suggestions, minor notes
	PriorityNormal                         // General feedback
	PriorityHigh                           // Errors that need attention
	PriorityUrgent                         // Build broken, critical errors
)

// FeedbackItem represents a piece of feedback to be spoken
type FeedbackItem struct {
	Message  string
	Priority FeedbackPriority
}

// FeedbackQueue manages prioritized feedback delivery
type FeedbackQueue struct {
	mu       sync.Mutex
	items    []FeedbackItem
	speaking bool
}

// NewFeedbackQueue creates a new feedback queue
func NewFeedbackQueue() *FeedbackQueue {
	return &FeedbackQueue{}
}

// Enqueue adds a feedback item to the queue
func (q *FeedbackQueue) Enqueue(item FeedbackItem) {
	q.mu.Lock()
	defer q.mu.Unlock()

	// Urgent items go to the front
	if item.Priority == PriorityUrgent {
		q.items = append([]FeedbackItem{item}, q.items...)
		return
	}

	// Insert in priority order (higher priority = earlier in queue)
	inserted := false
	for i, existing := range q.items {
		if item.Priority > existing.Priority {
			// Insert before this item
			q.items = append(q.items[:i+1], q.items[i:]...)
			q.items[i] = item
			inserted = true
			break
		}
	}
	if !inserted {
		q.items = append(q.items, item)
	}
}

// Dequeue removes and returns the highest-priority item, or nil if empty
func (q *FeedbackQueue) Dequeue() *FeedbackItem {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(q.items) == 0 {
		return nil
	}

	item := q.items[0]
	q.items = q.items[1:]
	return &item
}

// HasUrgent returns true if there are urgent items in the queue
func (q *FeedbackQueue) HasUrgent() bool {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(q.items) == 0 {
		return false
	}
	return q.items[0].Priority == PriorityUrgent
}

// Len returns the number of items in the queue
func (q *FeedbackQueue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

// Clear removes all items from the queue
func (q *FeedbackQueue) Clear() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.items = nil
}
