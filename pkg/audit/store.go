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

package audit

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Config configures the persistent bounded audit store.
type Config struct {
	// Path is the JSONL file used for persistence. An empty path disables
	// persistence and keeps records only in process memory.
	Path string
	// MaxRecords is the maximum number of retained records. Defaults to
	// DefaultMaxRecords when non-positive.
	MaxRecords int
	// QueueSize is the async write queue capacity.
	QueueSize int
}

// Store keeps the newest MaxRecords events in an in-memory ring and appends
// them to a JSONL file through a single writer goroutine.
type Store struct {
	cfg Config

	mu     sync.RWMutex
	ring   []Event
	head   int
	count  int
	nextID uint64

	queue chan Event

	file      *os.File
	diskLines int

	shutdown   chan struct{}
	writerDone chan struct{}
	closeOnce  sync.Once
	closed     atomic.Bool
}

// NewStore opens or creates the audit file, loads existing records, and starts
// the asynchronous writer.
func NewStore(cfg Config) (*Store, error) {
	if cfg.MaxRecords <= 0 {
		cfg.MaxRecords = DefaultMaxRecords
	}
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = DefaultQueueSize
	}
	if cfg.MaxRecords < 1 {
		return nil, errors.New("audit max records must be positive")
	}

	s := &Store{
		cfg:        cfg,
		ring:       make([]Event, cfg.MaxRecords),
		nextID:     1,
		queue:      make(chan Event, cfg.QueueSize),
		shutdown:   make(chan struct{}),
		writerDone: make(chan struct{}),
	}

	if cfg.Path != "" {
		if err := os.MkdirAll(filepath.Dir(cfg.Path), 0o755); err != nil {
			return nil, fmt.Errorf("create audit directory: %w", err)
		}
		events, err := loadEvents(cfg.Path)
		if err != nil {
			return nil, err
		}
		if len(events) > cfg.MaxRecords {
			events = events[len(events)-cfg.MaxRecords:]
			if err := rewriteEvents(cfg.Path, events); err != nil {
				return nil, fmt.Errorf("compact audit file: %w", err)
			}
		}
		for _, event := range events {
			s.pushRingLocked(event)
			if event.ID >= s.nextID {
				s.nextID = event.ID + 1
			}
		}
		s.diskLines = len(events)

		file, err := os.OpenFile(cfg.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return nil, fmt.Errorf("open audit file: %w", err)
		}
		s.file = file
	}

	go s.runWriter()
	return s, nil
}

// Record assigns an ID and timestamp, makes the event immediately queryable,
// and hands it to the persistence writer. The request path only pays for a
// bounded mutex update and a buffered channel send.
func (s *Store) Record(event Event) uint64 {
	s.mu.Lock()
	if event.Time <= 0 {
		event.Time = time.Now().UnixMilli()
	}
	event.CreatedAt = time.UnixMilli(event.Time).UTC().Format(time.RFC3339Nano)
	event.ID = s.nextID
	s.nextID++
	s.pushRingLocked(event)
	s.mu.Unlock()

	if !s.closed.Load() {
		select {
		case s.queue <- event:
		case <-s.shutdown:
		}
	}
	return event.ID
}

// Query returns matching records newest first.
func (s *Store) Query(filter Filter) (*Page, error) {
	if filter.Limit <= 0 {
		filter.Limit = DefaultLimit
	}
	if filter.Limit > MaxLimit {
		filter.Limit = MaxLimit
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	if filter.StartTime > 0 && filter.EndTime > 0 && filter.StartTime > filter.EndTime {
		return nil, errors.New("startTime must not be later than endTime")
	}
	if filter.Page > 0 && filter.PageSize > 0 {
		filter.Limit = min(filter.PageSize, MaxLimit)
		filter.Offset = (filter.Page - 1) * filter.PageSize
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	total := s.count
	page := &Page{
		Total:  total,
		Limit:  filter.Limit,
		Offset: filter.Offset,
		Items:  make([]Event, 0, min(filter.Limit, s.count)),
	}
	if filter.Page > 0 {
		page.Page = filter.Page
		page.PageSize = filter.PageSize
	}

	// Fast path for the common "latest 100 records" dashboard query.
	if filter.Operator == "" && filter.Action == "" &&
		filter.StartTime == 0 && filter.EndTime == 0 && filter.Offset == 0 {
		start := s.count - min(filter.Limit, s.count)
		for i := s.count - 1; i >= start; i-- {
			page.Items = append(page.Items, s.ring[(s.head+i)%len(s.ring)])
		}
		return page, nil
	}

	collected := make([]Event, 0, min(filter.Offset+filter.Limit, s.count))
	matchedTotal := 0
	for i := s.count - 1; i >= 0; i-- {
		event := s.ring[(s.head+i)%len(s.ring)]
		if !matches(event, filter) {
			continue
		}
		matchedTotal++
		if len(collected) < filter.Offset+filter.Limit {
			collected = append(collected, event)
		}
	}
	page.Total = matchedTotal
	if filter.Offset >= len(collected) {
		page.Items = []Event{}
		return page, nil
	}
	end := min(len(collected), filter.Offset+filter.Limit)
	page.Items = append(page.Items, collected[filter.Offset:end]...)
	return page, nil
}

// Len returns the number of records currently retained in memory.
func (s *Store) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.count
}

// Close drains queued records, performs a final bounded compaction when needed,
// and closes the persistence file.
func (s *Store) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		close(s.shutdown)
		<-s.writerDone
		if s.file != nil {
			if err := s.file.Sync(); err != nil {
				closeErr = err
			}
			if err := s.file.Close(); err != nil && closeErr == nil {
				closeErr = err
			}
		}
	})
	return closeErr
}

func (s *Store) pushRingLocked(event Event) {
	capacity := len(s.ring)
	if s.count < capacity {
		s.ring[(s.head+s.count)%capacity] = event
		s.count++
		return
	}
	// The ring is full: the slot at head is the oldest record. Overwrite it
	// and advance head so the ring always contains the newest MaxRecords.
	s.ring[s.head] = event
	s.head = (s.head + 1) % capacity
}

func (s *Store) snapshotChronological() []Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Event, s.count)
	for i := 0; i < s.count; i++ {
		out[i] = s.ring[(s.head+i)%len(s.ring)]
	}
	return out
}

func matches(event Event, filter Filter) bool {
	if filter.Operator != "" && !strings.EqualFold(event.Operator, filter.Operator) {
		return false
	}
	if filter.Action != "" && event.Action != filter.Action {
		return false
	}
	if filter.StartTime > 0 && event.Time < filter.StartTime {
		return false
	}
	if filter.EndTime > 0 && event.Time > filter.EndTime {
		return false
	}
	return true
}

func (s *Store) runWriter() {
	defer close(s.writerDone)
	batch := make([]Event, 0, 64)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		s.appendBatch(batch)
		batch = batch[:0]
	}

	for {
		select {
		case event := <-s.queue:
			batch = append(batch, event)
			// Drain whatever is already buffered without making the writer
			// wait for another scheduler slice.
			for len(batch) < 256 {
				select {
				case next := <-s.queue:
					batch = append(batch, next)
				default:
					goto batchReady
				}
			}
		batchReady:
			flush()
			s.compactIfNeeded(false)
		case <-s.shutdown:
			for {
				select {
				case event := <-s.queue:
					batch = append(batch, event)
				default:
					flush()
					s.compactIfNeeded(true)
					return
				}
			}
		}
	}
}

func (s *Store) appendBatch(batch []Event) {
	if s.file == nil {
		return
	}
	var data bytes.Buffer
	for _, event := range batch {
		line, err := json.Marshal(event)
		if err != nil {
			log.Printf("audit: marshal event %d failed: %v", event.ID, err)
			continue
		}
		data.Write(line)
		data.WriteByte('\n')
	}
	if data.Len() == 0 {
		return
	}
	if _, err := s.file.Write(data.Bytes()); err != nil {
		log.Printf("audit: append %d records failed: %v", len(batch), err)
		return
	}
	s.diskLines += len(batch)
}

func (s *Store) compactIfNeeded(force bool) {
	if s.file == nil || s.cfg.Path == "" {
		return
	}
	threshold := s.cfg.MaxRecords + compactBatchSize
	if !force && s.diskLines < threshold {
		return
	}

	events := s.snapshotChronological()
	if len(events) == 0 {
		return
	}
	if err := rewriteEvents(s.cfg.Path, events); err != nil {
		log.Printf("audit: compact %s failed: %v", s.cfg.Path, err)
		return
	}

	// rewriteEvents replaces the path atomically. Reopen the append handle so
	// subsequent writes go to the new inode.
	if err := s.file.Close(); err != nil {
		log.Printf("audit: close old file during compaction failed: %v", err)
	}
	file, err := os.OpenFile(s.cfg.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		log.Printf("audit: reopen compacted file failed: %v", err)
		return
	}
	s.file = file
	s.diskLines = len(events)
}

func loadEvents(path string) ([]Event, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("open audit file: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), maxAuditLineBytes)
	events := make([]Event, 0)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var event Event
		if err := json.Unmarshal(line, &event); err != nil {
			// A partial final line can remain after an unclean process exit.
			// Skip only that line and retain the committed records before it.
			log.Printf("audit: skip invalid record in %s: %v", path, err)
			continue
		}
		if event.Time <= 0 {
			event.Time = 0
		}
		if event.CreatedAt == "" && event.Time > 0 {
			event.CreatedAt = time.UnixMilli(event.Time).UTC().Format(time.RFC3339Nano)
		}
		events = append(events, event)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read audit file: %w", err)
	}
	slices.SortFunc(events, func(a, b Event) int {
		if result := cmp.Compare(a.ID, b.ID); result != 0 {
			return result
		}
		return cmp.Compare(a.Time, b.Time)
	})
	return events, nil
}

func rewriteEvents(path string, events []Event) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".audit-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp audit file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	encoder := json.NewEncoder(tmp)
	for _, event := range events {
		if err := encoder.Encode(event); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("encode audit record: %w", err)
		}
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync audit file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close audit file: %w", err)
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return fmt.Errorf("chmod audit file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace audit file: %w", err)
	}
	return nil
}

const maxAuditLineBytes = 1 << 20
