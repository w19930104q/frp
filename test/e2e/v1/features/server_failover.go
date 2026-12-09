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

package features

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/onsi/ginkgo/v2"

	"github.com/fatedier/frp/test/e2e/framework"
	"github.com/fatedier/frp/test/e2e/pkg/request"
)

var _ = ginkgo.Describe("[Feature: ServerFailover]", func() {
	f := framework.NewDefaultFramework()

	ginkgo.It("moves all proxies to backup server within 30 seconds after primary exits", func() {
		primaryPort := f.AllocPort()
		backupPort := f.AllocPort()
		primaryDashboardPort := f.AllocPort()
		backupDashboardPort := f.AllocPort()
		remotePort := f.AllocPort()

		primaryConfigPath := f.WriteTempFile("failover-primary-frps.toml", fmt.Sprintf(`
bindAddr = "127.0.0.1"
bindPort = %d
webServer.addr = "127.0.0.1"
webServer.port = %d
log.level = "info"
`, primaryPort, primaryDashboardPort))
		backupConfigPath := f.WriteTempFile("failover-backup-frps.toml", fmt.Sprintf(`
bindAddr = "127.0.0.1"
bindPort = %d
webServer.addr = "127.0.0.1"
webServer.port = %d
log.level = "info"
`, backupPort, backupDashboardPort))

		primaryProcess, _, err := f.StartFrps("-c", primaryConfigPath)
		framework.ExpectNoError(err)
		backupProcess, _, err := f.StartFrps("-c", backupConfigPath)
		framework.ExpectNoError(err)
		framework.ExpectNoError(framework.WaitForTCPReady(fmt.Sprintf("127.0.0.1:%d", primaryPort), 5*time.Second))
		framework.ExpectNoError(framework.WaitForTCPReady(fmt.Sprintf("127.0.0.1:%d", backupPort), 5*time.Second))

		clientConfigPath := f.WriteTempFile("failover-frpc.toml", fmt.Sprintf(`
loginFailExit = false
log.level = "info"

[[servers]]
name = "primary"
addr = "127.0.0.1"
port = %d

[[servers]]
name = "backup"
addr = "127.0.0.1"
port = %d

[serverFailover]
autoSwitchBack = false

[[proxies]]
name = "failover-tcp"
type = "tcp"
localPort = %d
remotePort = %d
`, primaryPort, backupPort, f.PortByName(framework.TCPEchoServerPort), remotePort))
		clientProcess, _, err := f.StartFrpc("-c", clientConfigPath)
		framework.ExpectNoError(err)

		framework.ExpectNoError(clientProcess.WaitForOutput("[failover-tcp] start proxy success", 1, 10*time.Second))
		framework.ExpectNoError(waitForFailoverProxy(remotePort, 5*time.Second))
		primaryClients := waitForFailoverClients(primaryDashboardPort, "primary", 1, 5*time.Second)
		framework.ExpectEqual(len(primaryClients), 1)

		start := time.Now()
		framework.ExpectNoError(primaryProcess.Stop())

		framework.ExpectNoError(clientProcess.WaitForOutput("login to server [backup] success", 1, 20*time.Second))
		framework.ExpectNoError(clientProcess.WaitForOutput("[failover-tcp] start proxy success", 2, 20*time.Second))
		remaining := 30*time.Second - time.Since(start)
		if remaining <= 0 {
			ginkgo.Fail("failover exceeded 30 seconds before proxy verification")
			return
		}
		framework.ExpectNoError(waitForFailoverProxy(remotePort, remaining))

		backupClients := waitForFailoverClients(backupDashboardPort, "backup", 1, 5*time.Second)
		framework.ExpectEqual(len(backupClients), 1)
		framework.ExpectEqual(backupClients[0].ServerName, "backup")

		// The backup dashboard must own exactly one registration for the proxy.
		proxies, err := getFailoverProxies(backupDashboardPort)
		framework.ExpectNoError(err)
		framework.ExpectEqual(len(proxies), 1)
		framework.ExpectEqual(proxies[0].Name, "failover-tcp")

		framework.ExpectNoError(backupProcess.Stop())
		framework.ExpectNoError(clientProcess.Stop())
	})
})

type failoverClient struct {
	ClientID   string `json:"clientID"`
	ServerName string `json:"serverName"`
	Online     bool   `json:"online"`
}

type failoverProxy struct {
	Name string `json:"name"`
}

func waitForFailoverClients(port int, serverName string, count int, timeout time.Duration) []failoverClient {
	deadline := time.Now().Add(timeout)
	var clients []failoverClient
	for time.Now().Before(deadline) {
		var err error
		clients, err = getFailoverClients(port)
		if err == nil && len(clients) == count {
			ok := true
			for _, client := range clients {
				if client.ServerName != serverName || !client.Online {
					ok = false
				}
			}
			if ok {
				return clients
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return clients
}

func getFailoverClients(port int) ([]failoverClient, error) {
	body, err := getFailoverDashboard(port, "/api/clients?status=online")
	if err != nil {
		return nil, err
	}
	var clients []failoverClient
	if err := json.Unmarshal(body, &clients); err != nil {
		return nil, err
	}
	return clients, nil
}

func getFailoverProxies(port int) ([]failoverProxy, error) {
	body, err := getFailoverDashboard(port, "/api/proxy/tcp")
	if err != nil {
		return nil, err
	}
	var resp struct {
		Proxies []failoverProxy `json:"proxies"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	return resp.Proxies, nil
}

func getFailoverDashboard(port int, path string) ([]byte, error) {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d%s", port, path))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dashboard returned status %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func waitForFailoverProxy(port int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		_, err := request.New().TCP().Port(port).Timeout(time.Second).Do()
		if err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("proxy on port %d was not available within %s", port, timeout)
}
