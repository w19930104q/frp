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

	"github.com/fatedier/frp/client/http/model"
	"github.com/fatedier/frp/pkg/audit"
	httppkg "github.com/fatedier/frp/pkg/util/http"
	"github.com/fatedier/frp/pkg/util/jsonx"
)

type setProxyEnabledRequest struct {
	Enabled *bool `json:"enabled"`
}

// SetStoreProxyEnabled records an explicit proxy start/stop transition and
// persists the enabled flag through the normal store update path.
func (c *Controller) SetStoreProxyEnabled(ctx *httppkg.Context) (any, error) {
	name := ctx.Param("name")
	if name == "" {
		err := httppkg.NewError(http.StatusBadRequest, "proxy name is required")
		return nil, err
	}

	body, err := ctx.Body()
	if err != nil {
		httpErr := httppkg.NewError(http.StatusBadRequest, "read request body error: "+err.Error())
		c.recordAudit(ctx, audit.ActionProxyEnable, "proxy", name, nil, httpErr)
		return nil, httpErr
	}
	var request setProxyEnabledRequest
	if err := jsonx.Unmarshal(body, &request); err != nil {
		httpErr := httppkg.NewError(http.StatusBadRequest, "parse JSON error: "+err.Error())
		c.recordAudit(ctx, audit.ActionProxyEnable, "proxy", name, nil, httpErr)
		return nil, httpErr
	}
	if request.Enabled == nil {
		httpErr := httppkg.NewError(http.StatusBadRequest, "enabled is required")
		c.recordAudit(ctx, audit.ActionProxyEnable, "proxy", name, nil, httpErr)
		return nil, httpErr
	}

	cfg, err := c.manager.GetStoreProxy(name)
	if err != nil {
		httpErr := c.toHTTPError(err)
		action := audit.ActionProxyEnable
		if !*request.Enabled {
			action = audit.ActionProxyDisable
		}
		c.recordAudit(ctx, action, "proxy", name, map[string]any{"enabled": *request.Enabled}, httpErr)
		return nil, httpErr
	}

	updatedCfg := cfg.Clone()
	previousEnabled := updatedCfg.GetBaseConfig().Enabled == nil || *updatedCfg.GetBaseConfig().Enabled
	enabled := *request.Enabled
	updatedCfg.GetBaseConfig().Enabled = &enabled

	updated, err := c.manager.UpdateStoreProxy(name, updatedCfg)
	if err != nil {
		httpErr := c.toHTTPError(err)
		action := audit.ActionProxyEnable
		if !enabled {
			action = audit.ActionProxyDisable
		}
		c.recordAudit(ctx, action, "proxy", name, map[string]any{
			"previousEnabled": previousEnabled,
			"enabled":         enabled,
		}, httpErr)
		return nil, httpErr
	}

	action := audit.ActionProxyEnable
	if !enabled {
		action = audit.ActionProxyDisable
	}
	c.recordAudit(ctx, action, "proxy", name, map[string]any{
		"previousEnabled": previousEnabled,
		"enabled":         enabled,
	}, nil)

	payload, err := model.ProxyDefinitionFromConfigurer(updated)
	if err != nil {
		return nil, httppkg.NewError(http.StatusInternalServerError, err.Error())
	}
	return payload, nil
}
