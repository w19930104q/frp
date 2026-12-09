// Copyright 2026 The frp Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package connlimit provides a fast, non-blocking per-proxy connection gate.
package connlimit

import (
	"errors"
	"sync"
	"sync/atomic"
)

// ErrLimitExceeded is returned when a proxy has reached its concurrent
// connection limit. Callers must not wait for a slot.
var ErrLimitExceeded = errors.New("maximum concurrent connections exceeded")

// ReleaseFunc releases one acquired connection slot. It is safe to call more
// than once.
type ReleaseFunc func()

// Gate tracks the number of active connections for one proxy. A limit of zero
// means that no limit is configured.
type Gate struct {
	limit  int64
	active atomic.Int64
}

// NewGate creates a connection gate. A non-positive limit disables enforcement.
func NewGate(limit int) *Gate {
	if limit < 0 {
		limit = 0
	}
	return &Gate{limit: int64(limit)}
}

// Limit returns the configured maximum number of connections. Zero means
// unlimited.
func (g *Gate) Limit() int {
	if g == nil {
		return 0
	}
	return int(g.limit)
}

// Active returns the current number of acquired slots.
func (g *Gate) Active() int64 {
	if g == nil {
		return 0
	}
	return g.active.Load()
}

// Acquire tries to reserve one slot without blocking. The returned release
// function must be called when the connection ends. When the limit is reached,
// it returns nil and false.
func (g *Gate) Acquire() (ReleaseFunc, bool) {
	if g == nil {
		return func() {}, true
	}

	if g.limit > 0 {
		for {
			current := g.active.Load()
			if current >= g.limit {
				return nil, false
			}
			if g.active.CompareAndSwap(current, current+1) {
				break
			}
		}
	} else {
		g.active.Add(1)
	}

	var releaseOnce sync.Once
	return func() {
		releaseOnce.Do(func() {
			g.active.Add(-1)
		})
	}, true
}
