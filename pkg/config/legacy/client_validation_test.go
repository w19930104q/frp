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

func TestUnmarshalClientConfFromIniRejectsMismatchedServerLists(t *testing.T) {
	_, err := UnmarshalClientConfFromIni([]byte(`
[common]
server_addr = primary.example
server_addrs = backup.example
server_names = backup, tertiary
`))
	require.ErrorContains(t, err, "server_names must have the same number of entries as server_addrs")

	_, err = UnmarshalClientConfFromIni([]byte(`
[common]
server_addr = primary.example
server_addrs = backup.example
server_ports = 7001, 7002
`))
	require.ErrorContains(t, err, "server_ports must have the same number of entries as server_addrs")
}

func TestUnmarshalClientConfFromIniRejectsInvalidServerPort(t *testing.T) {
	_, err := UnmarshalClientConfFromIni([]byte(`
[common]
server_addr = primary.example
server_addrs = backup.example
server_ports = not-a-port
`))
	require.ErrorContains(t, err, "invalid server_ports entry")
}
