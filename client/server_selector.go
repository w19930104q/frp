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
	"net"
	"strconv"

	v1 "github.com/fatedier/frp/pkg/config/v1"
)

type serverEndpoint struct {
	name   string
	common *v1.ClientCommonConfig
}

func buildServerEndpoints(common *v1.ClientCommonConfig) []serverEndpoint {
	if len(common.Servers) == 0 {
		return nil
	}

	endpoints := make([]serverEndpoint, 0, len(common.Servers))
	for _, server := range common.Servers {
		cfg := *common
		cfg.ServerAddr = server.Addr
		cfg.ServerPort = server.Port
		cfg.Servers = nil
		cfg.ServerFailover = v1.ClientServerFailoverConfig{}
		if cfg.Transport.TLS.ServerName == "" {
			cfg.Transport.TLS.ServerName = common.Transport.TLS.ServerName
		}

		name := server.Name
		if name == "" {
			name = net.JoinHostPort(server.Addr, strconv.Itoa(server.Port))
		}
		endpoints = append(endpoints, serverEndpoint{name: name, common: &cfg})
	}
	return endpoints
}
