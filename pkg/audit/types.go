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

// Package audit stores management-panel operation records.
package audit

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultMaxRecords is the safety cap used when configuration does not
	// specify a smaller or larger limit.
	DefaultMaxRecords = 100000
	// DefaultQueueSize buffers records between the request path and disk writer.
	DefaultQueueSize = 4096
	// DefaultLimit is the number of newest records returned by a query without
	// an explicit limit.
	DefaultLimit = 100
	// MaxLimit prevents a single query from copying an unbounded result set.
	MaxLimit = 1000

	// compactBatchSize triggers compaction after this many records exceed the
	// configured retention cap in the append-only file.
	compactBatchSize = 1024
)

// Action identifies the management operation represented by a record.
type Action string

const (
	ActionLogin         Action = "login"
	ActionLoginFailed   Action = "login_failed"
	ActionLogout        Action = "logout"
	ActionProxyCreate   Action = "proxy.create"
	ActionProxyUpdate   Action = "proxy.update"
	ActionProxyDelete   Action = "proxy.delete"
	ActionProxyEnable   Action = "proxy.enable"
	ActionProxyDisable  Action = "proxy.disable"
	ActionProxyReload   Action = "proxy.reload"
	ActionVisitorCreate Action = "visitor.create"
	ActionVisitorUpdate Action = "visitor.update"
	ActionVisitorDelete Action = "visitor.delete"
	ActionConfigUpdate  Action = "config.update"
	ActionConfigReload  Action = "config.reload"
	ActionClientStop    Action = "client.stop"
	ActionSystemPrune   Action = "system.prune"
	ActionAuditQuery    Action = "audit.query"
)

// Result is the outcome of an audited operation.
type Result string

const (
	ResultSuccess Result = "success"
	ResultFailure Result = "failure"
)

// Event is one immutable audit record.
type Event struct {
	// ID is monotonically increasing and assigned by the store.
	ID uint64 `json:"id"`
	// Time is the event time as Unix milliseconds.
	Time int64 `json:"time"`
	// CreatedAt is an RFC3339 representation of Time for UI clients.
	CreatedAt string `json:"createdAt,omitempty"`
	// Operator is the authenticated dashboard username.
	Operator string `json:"operator"`
	// Action is the normalized operation name.
	Action string `json:"action"`
	// ObjectType describes the kind of object being operated on.
	ObjectType string `json:"objectType,omitempty"`
	// ObjectID identifies the concrete object.
	ObjectID string `json:"objectId,omitempty"`
	// Result is success or failure.
	Result string `json:"result,omitempty"`
	// StatusCode is the HTTP response status when the event came from HTTP.
	StatusCode int `json:"statusCode,omitempty"`
	// IP is the remote address of the panel request.
	IP string `json:"ip,omitempty"`
	// UserAgent is the request user agent.
	UserAgent string `json:"userAgent,omitempty"`
	// Detail contains small non-sensitive context. It must not contain
	// passwords, tokens, or full configuration secrets.
	Detail map[string]any `json:"detail,omitempty"`
}

// Filter selects audit records. Time values are Unix milliseconds and are
// inclusive.
type Filter struct {
	Operator  string
	Action    string
	StartTime int64
	EndTime   int64
	Limit     int
	Offset    int
	Page      int
	PageSize  int
}

// Page is a newest-first page of audit records.
type Page struct {
	Total    int     `json:"total"`
	Page     int     `json:"page,omitempty"`
	PageSize int     `json:"pageSize,omitempty"`
	Limit    int     `json:"limit"`
	Offset   int     `json:"offset"`
	Items    []Event `json:"items"`
}

// QueryFromRequest builds a Filter from common audit query parameters.
func QueryFromRequest(r *http.Request) Filter {
	q := r.URL.Query()
	f := Filter{
		Operator: strings.TrimSpace(q.Get("operator")),
		Action:   strings.TrimSpace(q.Get("action")),
		Limit:    parsePositiveInt(q.Get("limit"), DefaultLimit),
		Offset:   parseNonNegativeInt(q.Get("offset"), 0),
		Page:     parsePositiveInt(q.Get("page"), 0),
		PageSize: parsePositiveInt(q.Get("pageSize"), 0),
	}
	if v := strings.TrimSpace(q.Get("startTime")); v != "" {
		f.StartTime = ParseTimeParam(v, false)
	}
	if v := strings.TrimSpace(q.Get("endTime")); v != "" {
		f.EndTime = ParseTimeParam(v, true)
	}

	// Page/pageSize takes precedence over limit/offset when page is supplied.
	if f.Page > 0 {
		if f.PageSize <= 0 {
			f.PageSize = DefaultLimit
		}
		f.Limit = f.PageSize
		f.Offset = (f.Page - 1) * f.PageSize
	}
	return f
}

// ParseTimeParam accepts Unix seconds, Unix milliseconds, RFC3339 timestamps,
// and calendar dates. For a date-only end value it returns the end of day.
func ParseTimeParam(value string, endOfDay bool) int64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if n, err := strconv.ParseInt(value, 10, 64); err == nil {
		// Seconds are around 1e9; milliseconds are around 1e12.
		if n < 1_000_000_000_000 {
			n *= 1000
		}
		return n
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t.UnixMilli()
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t.UnixMilli()
	}
	if t, err := time.ParseInLocation("2006-01-02", value, time.Local); err == nil {
		if endOfDay {
			t = t.Add(24*time.Hour - time.Millisecond)
		}
		return t.UnixMilli()
	}
	return 0
}

func parsePositiveInt(value string, fallback int) int {
	if value == "" {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func parseNonNegativeInt(value string, fallback int) int {
	if value == "" {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}
