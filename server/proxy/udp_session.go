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

package proxy

import (
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fatedier/frp/pkg/util/connlimit"
	"github.com/fatedier/frp/pkg/util/xlog"
	"github.com/fatedier/frp/server/metrics"
)

// UDP has no close notification. A short idle window keeps the dashboard and
// limit responsive after clients stop sending while avoiding per-packet
// session churn for ordinary request/response traffic.
const (
	defaultUDPSessionIdleTimeout   = 250 * time.Millisecond
	defaultUDPSessionSweepInterval = 50 * time.Millisecond
)

// udpSessionTracker treats each UDP source address as one logical UDP
// connection. UDP has no explicit close notification, so idle source sessions
// are reclaimed after a short inactivity timeout. All sessions use the same
// proxy Gate as TCP and HTTP connections.
type udpSessionTracker struct {
	gate      *connlimit.Gate
	xl        *xlog.Logger
	name      string
	proxyType string

	idleTimeout   time.Duration
	sweepInterval time.Duration
	now           func() time.Time

	mu       sync.Mutex
	sessions map[string]*udpSession

	stopCh    chan struct{}
	closeOnce sync.Once
	rejected  atomic.Int64
	lastLogAt atomic.Int64
}

type udpSession struct {
	lastSeen time.Time
	release  connlimit.ReleaseFunc
}

func newUDPSessionTracker(gate *connlimit.Gate, xl *xlog.Logger, name, proxyType string) *udpSessionTracker {
	tracker := &udpSessionTracker{
		gate:          gate,
		xl:            xl,
		name:          name,
		proxyType:     proxyType,
		idleTimeout:   defaultUDPSessionIdleTimeout,
		sweepInterval: defaultUDPSessionSweepInterval,
		now:           time.Now,
		sessions:      make(map[string]*udpSession),
		stopCh:        make(chan struct{}),
	}
	go tracker.sweepLoop()
	return tracker
}

func (t *udpSessionTracker) ObserveUserPacket(addr *net.UDPAddr) bool {
	if t == nil || addr == nil || t.gate == nil || t.gate.Limit() <= 0 {
		return true
	}

	key := addr.String()
	now := t.now()

	t.mu.Lock()
	if session, ok := t.sessions[key]; ok {
		session.lastSeen = now
		t.mu.Unlock()
		return true
	}
	t.mu.Unlock()

	releaseSlot, ok := t.gate.Acquire()
	if !ok {
		t.logRejection(addr)
		return false
	}

	metrics.Server.OpenConnection(t.name, t.proxyType)
	var releaseOnce sync.Once
	release := func() {
		releaseOnce.Do(func() {
			metrics.Server.CloseConnection(t.name, t.proxyType)
			releaseSlot()
		})
	}
	session := &udpSession{lastSeen: now, release: release}

	t.mu.Lock()
	if _, ok := t.sessions[key]; ok {
		t.mu.Unlock()
		release()
		return true
	}
	t.sessions[key] = session
	t.mu.Unlock()
	return true
}

func (t *udpSessionTracker) ActiveSessions() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.sessions)
}

func (t *udpSessionTracker) Close() {
	if t == nil {
		return
	}
	t.closeOnce.Do(func() {
		close(t.stopCh)
	})

	t.mu.Lock()
	sessions := t.sessions
	t.sessions = make(map[string]*udpSession)
	t.mu.Unlock()

	for _, session := range sessions {
		session.release()
	}
}

func (t *udpSessionTracker) sweepLoop() {
	ticker := time.NewTicker(t.sweepInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			t.sweepExpired()
		case <-t.stopCh:
			return
		}
	}
}

func (t *udpSessionTracker) sweepExpired() {
	now := t.now()
	var expired []*udpSession

	t.mu.Lock()
	for key, session := range t.sessions {
		if now.Sub(session.lastSeen) >= t.idleTimeout {
			delete(t.sessions, key)
			expired = append(expired, session)
		}
	}
	t.mu.Unlock()

	for _, session := range expired {
		session.release()
	}
}

func (t *udpSessionTracker) logRejection(addr *net.UDPAddr) {
	rejected := t.rejected.Add(1)
	nowNano := t.now().UnixNano()
	lastLogged := t.lastLogAt.Load()
	if nowNano-lastLogged < int64(time.Second) {
		return
	}
	if !t.lastLogAt.CompareAndSwap(lastLogged, nowNano) {
		return
	}
	if t.xl != nil {
		t.xl.Warnf("reject UDP packet from [%s] for proxy [%s]: maxConns=%d reached, rejected packets=%d",
			addr.String(), t.name, t.gate.Limit(), rejected)
	}
}
