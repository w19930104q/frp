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

package proxy

import (
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/util/connlimit"
	"github.com/fatedier/frp/pkg/util/xlog"
)

func TestBaseProxyAdmitConnectionUsesSharedCounter(t *testing.T) {
	cfg := &v1.TCPProxyConfig{
		ProxyBaseConfig: v1.ProxyBaseConfig{Name: "shared", Type: string(v1.ProxyTypeTCP), MaxConns: 1},
	}
	pxy := &BaseProxy{
		name:       "shared",
		configurer: cfg,
		connGate:   connlimit.NewGate(cfg.GetBaseConfig().MaxConns),
		xl:         xlog.New(),
	}

	first, ok := pxy.AdmitConnection()
	require.True(t, ok)
	require.Equal(t, 1, pxy.GetMaxConns())
	require.Equal(t, int64(1), pxy.GetActiveConns())

	_, ok = pxy.AdmitConnection()
	require.False(t, ok)
	require.Equal(t, int64(1), pxy.GetActiveConns())

	first()
	require.Equal(t, int64(0), pxy.GetActiveConns())

	second, ok := pxy.AdmitConnection()
	require.True(t, ok)
	require.Equal(t, int64(1), pxy.GetActiveConns())
	second()
	require.Equal(t, int64(0), pxy.GetActiveConns())
}
