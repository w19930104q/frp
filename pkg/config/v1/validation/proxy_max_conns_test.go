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

package validation

import (
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/fatedier/frp/pkg/config/v1"
)

func TestProxyBaseMaxConnsValidation(t *testing.T) {
	cfg := &v1.TCPProxyConfig{
		ProxyBaseConfig: v1.ProxyBaseConfig{
			Name:     "bad",
			Type:     string(v1.ProxyTypeTCP),
			MaxConns: -1,
		},
	}
	require.ErrorContains(t, ValidateProxyConfigurerForClient(cfg), "maxConns")
	require.ErrorContains(t, ValidateProxyConfigurerForServer(cfg, &v1.ServerConfig{}), "maxConns")

	cfg.GetBaseConfig().MaxConns = 0
	cfg.Complete()
	require.NoError(t, ValidateProxyConfigurerForClient(cfg))
	require.NoError(t, ValidateProxyConfigurerForServer(cfg, &v1.ServerConfig{}))
}
