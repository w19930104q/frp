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

package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"

	"github.com/fatedier/frp/pkg/audit"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	httppkg "github.com/fatedier/frp/pkg/util/http"
)

func TestSetStoreProxyEnabledRecordsTransition(t *testing.T) {
	store, err := audit.NewStore(audit.Config{Path: "", MaxRecords: 100, QueueSize: 10})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer store.Close()

	var updatedEnabled *bool
	manager := &fakeConfigManager{
		getStoreProxyFn: func(name string) (v1.ProxyConfigurer, error) {
			return newRawTCPProxyConfig(name), nil
		},
		updateStoreProxyFn: func(_ string, cfg v1.ProxyConfigurer) (v1.ProxyConfigurer, error) {
			updatedEnabled = cfg.GetBaseConfig().Enabled
			return cfg, nil
		},
	}
	controller := &Controller{manager: manager, auditStore: store}

	req := httptest.NewRequest(
		http.MethodPut,
		"/api/store/proxies/p1/enabled",
		strings.NewReader(`{"enabled":false}`),
	)
	req.SetBasicAuth("operator-a", "secret")
	req = mux.SetURLVars(req, map[string]string{"name": "p1"})
	ctx := httppkg.NewContext(httptest.NewRecorder(), req)

	if _, err := controller.SetStoreProxyEnabled(ctx); err != nil {
		t.Fatalf("SetStoreProxyEnabled: %v", err)
	}
	if updatedEnabled == nil || *updatedEnabled != false {
		t.Fatalf("updated enabled = %v, want false", updatedEnabled)
	}

	page, err := store.Query(audit.Filter{Operator: "operator-a", Limit: 10})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("audit page = %+v", page)
	}
	event := page.Items[0]
	if event.Action != string(audit.ActionProxyDisable) || event.ObjectType != "proxy" || event.ObjectID != "p1" {
		t.Fatalf("unexpected audit event: %+v", event)
	}
	if event.Result != string(audit.ResultSuccess) || event.Detail["enabled"].(bool) != false {
		t.Fatalf("audit detail/result mismatch: %+v", event)
	}
}
