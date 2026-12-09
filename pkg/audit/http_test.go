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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fatedier/frp/pkg/audit"
)

func TestHTTPMiddlewareRecordsClassifiedRequest(t *testing.T) {
	store, err := audit.NewStore(audit.Config{Path: "", MaxRecords: 100, QueueSize: 10})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer store.Close()

	rules := []audit.HTTPRule{
		{
			Method:      http.MethodDelete,
			Pattern:     "/api/store/proxies/{name}",
			Action:      audit.ActionProxyDelete,
			ObjectType:  "proxy",
			ObjectParam: "name",
		},
		{
			Method:      http.MethodPut,
			Pattern:     "/api/config",
			Action:      audit.ActionConfigUpdate,
			ObjectType:  "client_config",
			CaptureBody: true,
			HashBody:    true,
		},
	}
	middleware := (&audit.HTTPMiddleware{Store: store, Rules: rules}).Wrap

	t.Run("success with basic operator", func(t *testing.T) {
		handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		req := httptest.NewRequest(http.MethodDelete, "/api/store/proxies/ssh?x=1", nil)
		req.SetBasicAuth("alice", "secret")
		req.RemoteAddr = "203.0.113.9:51234"
		req.Header.Set("User-Agent", "audit-test")
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		if resp.Code != http.StatusNoContent {
			t.Fatalf("status = %d", resp.Code)
		}
		page, err := store.Query(audit.Filter{Operator: "alice", Limit: 10})
		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		if page.Total != 1 || len(page.Items) != 1 {
			t.Fatalf("records = %+v", page)
		}
		event := page.Items[0]
		if event.Action != "proxy.delete" || event.ObjectID != "ssh" || event.ObjectType != "proxy" {
			t.Fatalf("unexpected event: %+v", event)
		}
		if event.Result != "success" || event.StatusCode != 204 || event.IP != "203.0.113.9" || event.UserAgent != "audit-test" {
			t.Fatalf("event context mismatch: %+v", event)
		}
	})

	t.Run("failure is recorded", func(t *testing.T) {
		handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "not found", http.StatusNotFound)
		}))
		req := httptest.NewRequest(http.MethodDelete, "/api/store/proxies/missing", nil)
		req.SetBasicAuth("bob", "wrong")
		handler.ServeHTTP(httptest.NewRecorder(), req)
		page, err := store.Query(audit.Filter{Operator: "bob", Limit: 10})
		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		if page.Total != 1 {
			t.Fatalf("expected one failure record, got %+v", page)
		}
		event := page.Items[0]
		if event.Result != "failure" || event.StatusCode != 404 || event.ObjectID != "missing" {
			t.Fatalf("failure event mismatch: %+v", event)
		}
	})

	t.Run("body hash does not retain body", func(t *testing.T) {
		handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(body)
			w.WriteHeader(http.StatusOK)
		}))
		payload := `{"auth":{"token":"super-secret-token"},"name":"cfg"}`
		req := httptest.NewRequest(http.MethodPut, "/api/config", strings.NewReader(payload))
		req.SetBasicAuth("admin", "admin")
		handler.ServeHTTP(httptest.NewRecorder(), req)
		page, err := store.Query(audit.Filter{Action: "config.update", Limit: 10})
		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		if page.Total != 1 {
			t.Fatalf("config records = %+v", page)
		}
		event := page.Items[0]
		if event.Detail["bodyBytes"].(int) != len(payload) {
			t.Fatalf("body size detail mismatch: %+v", event.Detail)
		}
		if event.Detail["bodySha256"] == "" {
			t.Fatalf("missing body hash: %+v", event.Detail)
		}
		raw, _ := json.Marshal(event)
		if strings.Contains(string(raw), "super-secret-token") {
			t.Fatalf("audit record leaked request secret: %s", raw)
		}
	})
}

func TestQueryFromRequestTimeParameters(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/audit?operator=alice&startTime=1700000000&endTime=1700000100000&page=2&pageSize=25", nil)
	filter := audit.QueryFromRequest(req)
	if filter.Operator != "alice" || filter.Page != 2 || filter.PageSize != 25 || filter.Limit != 25 || filter.Offset != 25 {
		t.Fatalf("pagination filter mismatch: %+v", filter)
	}
	if filter.StartTime != 1_700_000_000_000 {
		t.Fatalf("seconds start not normalized: %d", filter.StartTime)
	}
	if filter.EndTime != 1_700_000_100_000 {
		t.Fatalf("millisecond end changed: %d", filter.EndTime)
	}
}
