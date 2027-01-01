package server

import (
	"context"
	"sync"
)

// 并发限制的默认值与边界。最大并发数用于保护 SQLite 与 CPU，避免大量并发检索拖慢整体响应。
const (
	DefaultMaxConcurrent = 64
	MinMaxConcurrent     = 1
	MaxMaxConcurrent     = 1024
)

// Limiter 是支持运行时调整上限的请求并发限制器。
// 当并发请求达到上限时，新请求进入等待队列（FIFO 公平唤醒），直到有请求释放名额或等待超时。
type Limiter struct {
	mu      sync.Mutex
	limit   int
	active  int
	waiting int
	total   uint64
	refused uint64
	notify  chan struct{}
}

// NewLimiter 创建并发限制器；limit 超出范围时会被钳制到合法区间。
func NewLimiter(limit int) *Limiter {
	return &Limiter{limit: clampConcurrency(limit), notify: make(chan struct{})}
}

func clampConcurrency(n int) int {
	if n <= 0 {
		return DefaultMaxConcurrent
	}
	if n < MinMaxConcurrent {
		return MinMaxConcurrent
	}
	if n > MaxMaxConcurrent {
		return MaxMaxConcurrent
	}
	return n
}

// SetLimit 在运行时调整并发上限；调大后立即唤醒等待中的请求，调小后不影响已在执行的请求。
func (l *Limiter) SetLimit(n int) {
	n = clampConcurrency(n)
	l.mu.Lock()
	if n == l.limit {
		l.mu.Unlock()
		return
	}
	l.limit = n
	l.broadcastLocked()
	l.mu.Unlock()
}

// Limit 返回当前并发上限。
func (l *Limiter) Limit() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.limit
}

// Acquire 申请一个并发名额；上下文取消或超时时返回上下文错误。
func (l *Limiter) Acquire(ctx context.Context) error {
	for {
		l.mu.Lock()
		if l.active < l.limit {
			l.active++
			l.total++
			l.mu.Unlock()
			return nil
		}
		ch := l.notify
		l.waiting++
		l.mu.Unlock()

		select {
		case <-ch:
			l.mu.Lock()
			l.waiting--
			l.mu.Unlock()
		case <-ctx.Done():
			l.mu.Lock()
			l.waiting--
			l.refused++
			l.mu.Unlock()
			return ctx.Err()
		}
	}
}

// Release 释放一个并发名额并唤醒等待者。必须与成功的 Acquire 成对调用。
func (l *Limiter) Release() {
	l.mu.Lock()
	if l.active > 0 {
		l.active--
	}
	l.broadcastLocked()
	l.mu.Unlock()
}

func (l *Limiter) broadcastLocked() {
	close(l.notify)
	l.notify = make(chan struct{})
}

// LimiterSnapshot 是并发限制器的瞬时状态。
type LimiterSnapshot struct {
	Limit   int    `json:"max_concurrent"`
	Active  int    `json:"active"`
	Waiting int    `json:"waiting"`
	Total   uint64 `json:"total_requests"`
	Refused uint64 `json:"refused_requests"`
}

// Snapshot 返回限制器的瞬时统计。
func (l *Limiter) Snapshot() LimiterSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	return LimiterSnapshot{Limit: l.limit, Active: l.active, Waiting: l.waiting, Total: l.total, Refused: l.refused}
}
