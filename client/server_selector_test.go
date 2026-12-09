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

package client

import (
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/fatedier/frp/pkg/config/v1"
)

func TestBuildServerEndpointsSingleServerPreservesConfig(t *testing.T) {
	common := &v1.ClientCommonConfig{
		ServerAddr: "primary.example",
		ServerPort: 7000,
	}
	require.NoError(t, common.Complete())

	endpoints := buildServerEndpoints(common)
	require.Len(t, endpoints, 1)
	require.Equal(t, "primary.example", endpoints[0].name)
	require.Same(t, common, endpoints[0].common)
	require.Equal(t, "primary.example", endpoints[0].common.ServerAddr)
	require.Equal(t, 7000, endpoints[0].common.ServerPort)
}

func TestBuildServerEndpointsAppliesPerServerAddress(t *testing.T) {
	common := &v1.ClientCommonConfig{
		ServerAddr: "primary.example",
		ServerPort: 7000,
		Servers: []v1.ClientServerEndpoint{
			{Name: "primary", Addr: "primary.example", Port: 7001},
			{Addr: "backup.example"},
		},
	}
	require.NoError(t, common.Complete())

	endpoints := buildServerEndpoints(common)
	require.Len(t, endpoints, 2)
	require.Equal(t, "primary", endpoints[0].name)
	require.Equal(t, "primary.example:7001", endpoints[0].common.Transport.TLS.ServerName)
	require.Equal(t, "backup.example:7000", endpoints[1].name)
	require.Equal(t, "backup.example", endpoints[1].common.ServerAddr)
	require.Equal(t, 7000, endpoints[1].common.ServerPort)
}
