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
	"errors"
	"net/http"

	"github.com/fatedier/frp/pkg/audit"
	httppkg "github.com/fatedier/frp/pkg/util/http"
)

// NewClientAuditMiddleware builds audit rules for the frpc management panel.
func NewClientAuditMiddleware(store *audit.Store) *audit.HTTPMiddleware {
	return &audit.HTTPMiddleware{
		Store: store,
		Rules: ClientAuditRules(),
	}
}

// ClientAuditRules cover every state-changing panel API. The dedicated
// proxy enabled endpoint records its precise enable/disable transition itself.
func ClientAuditRules() []audit.HTTPRule {
	return []audit.HTTPRule{
		{
			Method:        http.MethodGet,
			Pattern:       "/",
			Action:        audit.ActionLogin,
			FailureAction: audit.ActionLoginFailed,
			ObjectType:    "dashboard",
			ObjectID:      "frpc",
		},
		{
			Method:     http.MethodGet,
			Pattern:    "/api/reload",
			Action:     audit.ActionConfigReload,
			ObjectType: "client_config",
			ObjectID:   "file",
		},
		{
			Method:     http.MethodPost,
			Pattern:    "/api/stop",
			Action:     audit.ActionClientStop,
			ObjectType: "frpc",
			ObjectID:   "local",
		},
		{
			Method:      http.MethodPut,
			Pattern:     "/api/config",
			Action:      audit.ActionConfigUpdate,
			ObjectType:  "client_config",
			ObjectID:    "file",
			CaptureBody: true,
			HashBody:    true,
		},
		{
			Method:        http.MethodPost,
			Pattern:       "/api/store/proxies",
			Action:        audit.ActionProxyCreate,
			ObjectType:    "proxy",
			CaptureBody:   true,
			BodyNameField: "name",
		},
		{
			Method:        http.MethodPut,
			Pattern:       "/api/store/proxies/{name}",
			Action:        audit.ActionProxyUpdate,
			ObjectType:    "proxy",
			ObjectParam:   "name",
			CaptureBody:   true,
			BodyNameField: "name",
		},
		{
			Method:      http.MethodDelete,
			Pattern:     "/api/store/proxies/{name}",
			Action:      audit.ActionProxyDelete,
			ObjectType:  "proxy",
			ObjectParam: "name",
		},
		{
			Method:        http.MethodPost,
			Pattern:       "/api/store/visitors",
			Action:        audit.ActionVisitorCreate,
			ObjectType:    "visitor",
			CaptureBody:   true,
			BodyNameField: "name",
		},
		{
			Method:        http.MethodPut,
			Pattern:       "/api/store/visitors/{name}",
			Action:        audit.ActionVisitorUpdate,
			ObjectType:    "visitor",
			ObjectParam:   "name",
			CaptureBody:   true,
			BodyNameField: "name",
		},
		{
			Method:      http.MethodDelete,
			Pattern:     "/api/store/visitors/{name}",
			Action:      audit.ActionVisitorDelete,
			ObjectType:  "visitor",
			ObjectParam: "name",
		},
	}
}

func (c *Controller) recordAudit(
	ctx *httppkg.Context,
	action audit.Action,
	objectType string,
	objectID string,
	detail map[string]any,
	operationErr error,
) {
	if c == nil || c.auditStore == nil {
		return
	}
	event := audit.Event{
		Action:     string(action),
		ObjectType: objectType,
		ObjectID:   objectID,
		Result:     string(audit.ResultSuccess),
		IP:         audit.ClientIP(ctx.Req),
		UserAgent:  ctx.Req.UserAgent(),
		Detail:     detail,
	}
	if user, _, ok := ctx.Req.BasicAuth(); ok {
		event.Operator = user
	}
	if operationErr != nil {
		event.Result = string(audit.ResultFailure)
		var httpErr *httppkg.Error
		if errors.As(operationErr, &httpErr) {
			event.StatusCode = httpErr.Code
		} else {
			event.StatusCode = http.StatusInternalServerError
		}
	}
	c.auditStore.Record(event)
}
