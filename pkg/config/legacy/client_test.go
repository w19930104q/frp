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

package legacy

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnmarshalClientConfFromIniWithMultipleServers(t *testing.T) {
	content := []byte(`
[common]
server_addr = primary.example
server_port = 7000
server_addrs = backup.example, tertiary.example
server_names = backup, tertiary
server_ports = 7001, 7002
auto_switch_back = true
server_failover_check_interval = 5
`)

	cfg, err := UnmarshalClientConfFromIni(content)
	require.NoError(t, err)
	require.Equal(t, []string{"backup.example", "tertiary.example"}, cfg.ServerAddrs)
	require.Equal(t, []string{"backup", "tertiary"}, cfg.ServerNames)
	require.Equal(t, []int{7001, 7002}, cfg.ServerPorts)
	require.True(t, cfg.AutoSwitchBack)
	require.EqualValues(5, cfg.ServerFailoverCheckInterval)

	converted := Convert_ClientCommonConf_To_v1(&cfg)
	require.Len(t, converted.Servers, 3)
	require.Equal(t, "primary.example", converted.Servers[0].Addr)
	require.Equal(t, 7000, converted.Servers[0].Port)
	require.Equal(t, "backup", converted.Servers[1].Name)
	require.Equal(t, "backup.example", converted.Servers[1].Addr)
	require.Equal(t, 7001, converted.Servers[1].Port)
	require.Equal(t, "tertiary", converted.Servers[2].Name)
	require.Equal(t, 7002, converted.Servers[2].Port)
	require.True(t, *converted.ServerFailover.AutoSwitchBack)
	require.EqualValues(5, converted.ServerFailover.CheckInterval)
}
