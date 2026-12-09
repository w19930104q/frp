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

package audit_test

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/fatedier/frp/pkg/audit"
)

func newTestStore(t *testing.T, maxRecords int) *audit.Store {
	t.Helper()
	store, err := audit.NewStore(audit.Config{
		Path:       filepath.Join(t.TempDir(), "audit.jsonl"),
		MaxRecords: maxRecords,
		QueueSize:  128,
	})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestStoreRetainsNewestAndEvictsOldest(t *testing.T) {
	store := newTestStore(t, 5)
	base := time.UnixMilli(1_700_000_000_000)
	for i := 1; i <= 12; i++ {
		store.Record(audit.Event{
			Operator:   fmt.Sprintf("user-%d", i%3),
			Action:     string(audit.ActionProxyDelete),
			ObjectType: "proxy",
			ObjectID:   fmt.Sprintf("proxy-%d", i),
			Time:       base.Add(time.Duration(i) * time.Second).UnixMilli(),
		})
	}

	page, err := store.Query(audit.Filter{Limit: 100})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if page.Total != 5 || len(page.Items) != 5 {
		t.Fatalf("unexpected page: total=%d items=%d", page.Total, len(page.Items))
	}
	if page.Items[0].ObjectID != "proxy-12" || page.Items[4].ObjectID != "proxy-8" {
		t.Fatalf("records are not newest-first with cap: %+v", page.Items)
	}
	if page.Items[0].ID != 12 || page.Items[4].ID != 8 {
		t.Fatalf("unexpected IDs: %+v", page.Items)
	}
}

func TestStorePersistsAcrossRestartAndEnforcesCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	store, err := audit.NewStore(audit.Config{Path: path, MaxRecords: 10, QueueSize: 64})
	if err != nil {
		t.Fatalf("first NewStore: %v", err)
	}
	for i := 1; i <= 25; i++ {
		store.Record(audit.Event{
			Operator: "admin",
			Action:   string(audit.ActionProxyEnable),
			ObjectID: fmt.Sprintf("p-%02d", i),
			Time:     int64(1_700_000_000_000 + i*1000),
		})
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close first store: %v", err)
	}

	reopened, err := audit.NewStore(audit.Config{Path: path, MaxRecords: 10, QueueSize: 64})
	if err != nil {
		t.Fatalf("reopen NewStore: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })

	if reopened.Len() != 10 {
		t.Fatalf("reopened len = %d, want 10", reopened.Len())
	}
	page, err := reopened.Query(audit.Filter{Operator: "admin", Limit: 100})
	if err != nil {
		t.Fatalf("Query after restart: %v", err)
	}
	if page.Total != 10 || page.Items[0].ObjectID != "p-25" || page.Items[9].ObjectID != "p-16" {
		t.Fatalf("persisted capped records mismatch: %+v", page.Items)
	}
}

func TestStoreQueryFiltersOperatorAndTimeRange(t *testing.T) {
	store := newTestStore(t, 100)
	start := int64(1_700_000_000_000)
	events := []audit.Event{
		{Operator: "alice", Action: "proxy.delete", ObjectID: "a1", Time: start},
		{Operator: "bob", Action: "config.update", ObjectID: "c1", Time: start + 1000},
		{Operator: "alice", Action: "proxy.enable", ObjectID: "a2", Time: start + 2000},
		{Operator: "alice", Action: "proxy.disable", ObjectID: "a3", Time: start + 3000},
	}
	for _, event := range events {
		store.Record(event)
	}

	page, err := store.Query(audit.Filter{Operator: "alice", Limit: 100})
	if err != nil {
		t.Fatalf("operator query: %v", err)
	}
	if page.Total != 3 || len(page.Items) != 3 {
		t.Fatalf("operator filter returned total=%d items=%d", page.Total, len(page.Items))
	}
	if page.Items[0].ObjectID != "a3" || page.Items[2].ObjectID != "a1" {
		t.Fatalf("operator order mismatch: %+v", page.Items)
	}

	rangePage, err := store.Query(audit.Filter{
		StartTime: start + 1500,
		EndTime:   start + 2500,
		Limit:     100,
	})
	if err != nil {
		t.Fatalf("time range query: %v", err)
	}
	if rangePage.Total != 1 || rangePage.Items[0].ObjectID != "a2" {
		t.Fatalf("time range mismatch: %+v", rangePage.Items)
	}

	actionPage, err := store.Query(audit.Filter{Action: "config.update", Limit: 100})
	if err != nil {
		t.Fatalf("action query: %v", err)
	}
	if actionPage.Total != 1 || actionPage.Items[0].ObjectID != "c1" {
		t.Fatalf("action filter mismatch: %+v", actionPage.Items)
	}
}

func TestStoreConcurrentRecordsAllRetained(t *testing.T) {
	store := newTestStore(t, 10000)
	const goroutines = 20
	const perGoroutine = 100
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perGoroutine; i++ {
				store.Record(audit.Event{
					Operator: fmt.Sprintf("operator-%d", g%4),
					Action:   string(audit.ActionProxyDelete),
					ObjectID: fmt.Sprintf("g%d-p%d", g, i),
				})
			}
		}(g)
	}
	wg.Wait()

	if store.Len() != goroutines*perGoroutine {
		t.Fatalf("len = %d, want %d", store.Len(), goroutines*perGoroutine)
	}
	seenIDs := make(map[uint64]struct{}, goroutines*perGoroutine)
	for offset := 0; offset < goroutines*perGoroutine; offset += audit.MaxLimit {
		page, err := store.Query(audit.Filter{Limit: audit.MaxLimit, Offset: offset})
		if err != nil {
			t.Fatalf("paged query offset %d: %v", offset, err)
		}
		for _, event := range page.Items {
			if _, exists := seenIDs[event.ID]; exists {
				t.Fatalf("duplicate record ID %d", event.ID)
			}
			seenIDs[event.ID] = struct{}{}
		}
	}
	if len(seenIDs) != goroutines*perGoroutine {
		t.Fatalf("unique IDs = %d, want %d", len(seenIDs), goroutines*perGoroutine)
	}
}

func TestQueryLatest100With100000RecordsUnderOneSecond(t *testing.T) {
	store, err := audit.NewStore(audit.Config{
		Path:       "",
		MaxRecords: 100000,
		QueueSize:  100000,
	})
	if err != nil {
		t.Fatalf("NewStore memory: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	base := time.Now().Add(-100000 * time.Second)
	for i := 0; i < 100000; i++ {
		store.Record(audit.Event{
			Operator: fmt.Sprintf("operator-%d", i%50),
			Action:   "proxy.update",
			ObjectID: fmt.Sprintf("proxy-%d", i),
			Time:     base.Add(time.Duration(i) * time.Second).UnixMilli(),
		})
	}

	start := time.Now()
	page, err := store.Query(audit.Filter{Limit: 100})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(page.Items) != 100 || page.Total != 100000 {
		t.Fatalf("latest page mismatch: total=%d items=%d", page.Total, len(page.Items))
	}
	if page.Items[0].ObjectID != "proxy-99999" {
		t.Fatalf("latest item = %s", page.Items[0].ObjectID)
	}
	if elapsed > time.Second {
		t.Fatalf("latest 100 query took %s, want < 1s", elapsed)
	}

	filterStart := time.Now()
	filtered, err := store.Query(audit.Filter{Operator: "operator-1", Limit: 100})
	filterElapsed := time.Since(filterStart)
	if err != nil {
		t.Fatalf("operator query on 100k records: %v", err)
	}
	if filtered.Total != 2000 || len(filtered.Items) != 100 {
		t.Fatalf("operator filtered page mismatch: total=%d items=%d", filtered.Total, len(filtered.Items))
	}
	if filterElapsed > time.Second {
		t.Fatalf("operator query took %s, want < 1s", filterElapsed)
	}
}

func BenchmarkQueryLatest100With100000Records(b *testing.B) {
	store, err := audit.NewStore(audit.Config{
		Path:       "",
		MaxRecords: 100000,
		QueueSize:  100000,
	})
	if err != nil {
		b.Fatalf("NewStore: %v", err)
	}
	defer store.Close()
	for i := 0; i < 100000; i++ {
		store.Record(audit.Event{ObjectID: fmt.Sprintf("proxy-%d", i)})
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		page, err := store.Query(audit.Filter{Limit: 100})
		if err != nil || len(page.Items) != 100 {
			b.Fatalf("query failed: err=%v items=%d", err, len(page.Items))
		}
	}
}

func BenchmarkRecord(b *testing.B) {
	store, err := audit.NewStore(audit.Config{Path: "", MaxRecords: 1_000_000, QueueSize: 10000})
	if err != nil {
		b.Fatalf("NewStore: %v", err)
	}
	defer store.Close()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		store.Record(audit.Event{Operator: "admin", Action: "proxy.delete", ObjectID: "p"})
	}
}
