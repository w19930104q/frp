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

package connlimit

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGateEnforcesLimitAndReleasesSlots(t *testing.T) {
	gate := NewGate(2)

	first, ok := gate.Acquire()
	require.True(t, ok)
	second, ok := gate.Acquire()
	require.True(t, ok)
	require.Equal(t, int64(2), gate.Active())

	_, ok = gate.Acquire()
	require.False(t, ok)
	require.Equal(t, int64(2), gate.Active())

	first()
	require.Equal(t, int64(1), gate.Active())

	third, ok := gate.Acquire()
	require.True(t, ok)
	require.Equal(t, int64(2), gate.Active())

	second()
	third()
	require.Equal(t, int64(0), gate.Active())

	// Releasing the same lease repeatedly must not make the counter negative.
	third()
	require.Equal(t, int64(0), gate.Active())
}

func TestGateZeroLimitMeansUnlimited(t *testing.T) {
	gate := NewGate(0)
	releases := make([]ReleaseFunc, 0, 128)

	for range 128 {
		release, ok := gate.Acquire()
		require.True(t, ok)
		releases = append(releases, release)
	}
	require.Equal(t, int64(128), gate.Active())

	for _, release := range releases {
		release()
	}
	require.Equal(t, int64(0), gate.Active())
}

func TestGateConcurrentAcquireNeverExceedsLimit(t *testing.T) {
	const limit = 32
	const goroutines = 512

	gate := NewGate(limit)
	var wg sync.WaitGroup
	active := make(chan struct{}, limit)

	for range goroutines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release, ok := gate.Acquire()
			if !ok {
				return
			}
			defer release()

			active <- struct{}{}
			<-active
		}()
	}

	wg.Wait()
	require.Equal(t, int64(0), gate.Active())
}

func BenchmarkGateAcquireRelease(b *testing.B) {
	gate := NewGate(1000000)
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			release, ok := gate.Acquire()
			if !ok {
				b.Fatal("unexpected limit exceeded")
			}
			release()
		}
	})
}
