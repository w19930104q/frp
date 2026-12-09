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
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fatedier/frp/pkg/util/connlimit"
)

func TestUDPSessionTrackerSharesGateAndReclaimsIdleSessions(t *testing.T) {
	var nowNano atomic.Int64
	nowNano.Store(time.Unix(0, 0).UnixNano())
	now := func() time.Time { return time.Unix(0, nowNano.Load()) }

	tracker := &udpSessionTracker{
		gate:          connlimit.NewGate(2),
		name:          "udp",
		proxyType:     "udp",
		idleTimeout:   20 * time.Millisecond,
		sweepInterval: 5 * time.Millisecond,
		now:           now,
		sessions:      make(map[string]*udpSession),
		stopCh:        make(chan struct{}),
	}
	go tracker.sweepLoop()
	t.Cleanup(tracker.Close)

	first := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 10001}
	second := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 10002}
	third := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 10003}

	require.True(t, tracker.ObserveUserPacket(first))
	require.True(t, tracker.ObserveUserPacket(second))
	require.Equal(t, int64(2), tracker.gate.Active())
	require.Equal(t, 2, tracker.ActiveSessions())

	// The same source address is one UDP connection even when it sends more packets.
	require.True(t, tracker.ObserveUserPacket(first))
	require.Equal(t, int64(2), tracker.gate.Active())

	// A new source is rejected immediately while the shared gate is full.
	require.False(t, tracker.ObserveUserPacket(third))
	require.Equal(t, int64(2), tracker.gate.Active())

	// Advance the fake clock past the idle timeout and wait for the sweeper.
	nowNano.Add(int64(30 * time.Millisecond))
	require.Eventually(t, func() bool {
		return tracker.ActiveSessions() == 0 && tracker.gate.Active() == 0
	}, time.Second, 10*time.Millisecond)

	// Reclaimed slots are available to a new UDP source.
	require.True(t, tracker.ObserveUserPacket(third))
	require.Equal(t, int64(1), tracker.gate.Active())
	require.Equal(t, 1, tracker.ActiveSessions())
}

func TestUDPSessionTrackerWithoutLimitObservesAllSources(t *testing.T) {
	tracker := &udpSessionTracker{
		gate:     connlimit.NewGate(0),
		sessions: make(map[string]*udpSession),
	}
	addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 20001}
	require.True(t, tracker.ObserveUserPacket(addr))
	require.Equal(t, int64(0), tracker.gate.Active())
	require.Equal(t, 0, tracker.ActiveSessions())
}
