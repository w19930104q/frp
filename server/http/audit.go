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
	"github.com/fatedier/frp/pkg/audit"
)

// NewServerAuditMiddleware builds the audit rules for the frps dashboard.
func NewServerAuditMiddleware(store *audit.Store) *audit.HTTPMiddleware {
	return &audit.HTTPMiddleware{
		Store: store,
		Rules: ServerAuditRules(),
	}
}

// ServerAuditRules classifies state-changing and entry requests on the frps
// dashboard. Read-only list/detail/traffic queries are intentionally omitted.
func ServerAuditRules() []audit.HTTPRule {
	return []audit.HTTPRule{
		{
			Method:        "GET",
			Pattern:       "/",
			Action:        audit.ActionLogin,
			FailureAction: audit.ActionLoginFailed,
			ObjectType:    "dashboard",
			ObjectID:      "frps",
		},
		{
			Method:           "DELETE",
			Pattern:          "/api/proxies",
			Action:           audit.ActionProxyDelete,
			ObjectType:       "offline_proxy_statistics",
			ObjectQueryParam: "status",
		},
		{
			Method:           "POST",
			Pattern:          "/api/v2/system/prune",
			Action:           audit.ActionProxyDelete,
			ObjectType:       "offline_proxies",
			ObjectQueryParam: "type",
			QueryMatch:       map[string]string{"type": "offline_proxies"},
		},
		{
			Method:           "POST",
			Pattern:          "/api/v2/system/prune",
			Action:           audit.ActionSystemPrune,
			ObjectType:       "system",
			ObjectQueryParam: "type",
		},
	}
}
