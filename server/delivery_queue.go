package main

import (
	"context"
	"sync"
)

type enqueueDelivery func(target, string, func())

type deliveryJob struct {
	key  string
	send func()
}

// Keep at most one job per account in flight on this channel. After a send
// the account goes to the back of the queue, even if it has many devices.
type deliveryQueue struct {
	mu      sync.Mutex
	ready   chan string
	byUser  map[string][]deliveryJob
	pending map[string]bool
}

func startDeliveryQueue(ctx context.Context, wg *sync.WaitGroup, workers int) *deliveryQueue {
	q := &deliveryQueue{
		ready:   make(chan string, 512),
		byUser:  make(map[string][]deliveryJob),
		pending: make(map[string]bool),
	}
	for range workers {
		wg.Go(func() {
			for ctx.Err() == nil {
				select {
				case <-ctx.Done():
					return
				case uid := <-q.ready:
					q.runNext(ctx, uid)
				}
			}
		})
	}
	return q
}

func (q *deliveryQueue) add(uid, key string, send func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	jobs := q.byUser[uid]
	// No DB attempt has been claimed yet. If full, the next sweep can
	// reconsider the job from the outbox or the live reminder window.
	if q.pending[key] || len(q.pending) >= cap(q.ready) || len(jobs) >= 32 {
		return
	}
	q.pending[key] = true
	q.byUser[uid] = append(jobs, deliveryJob{key, send})
	if len(jobs) == 0 {
		// At most one ready entry per account, bounded by len(pending).
		q.ready <- uid
	}
}

func (q *deliveryQueue) runNext(ctx context.Context, uid string) {
	q.mu.Lock()
	job := q.byUser[uid][0]
	q.mu.Unlock()
	if ctx.Err() == nil {
		job.send()
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.pending, job.key)
	jobs := q.byUser[uid]
	jobs[0] = deliveryJob{}
	if len(jobs) == 1 {
		delete(q.byUser, uid)
	} else {
		q.byUser[uid] = jobs[1:]
		q.ready <- uid
	}
}
