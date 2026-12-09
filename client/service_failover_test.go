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
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fatedier/frp/pkg/config/source"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/msg"
)

type pipeServer struct {
	logins     chan msg.Login
	serverName string
	current    atomic.Pointer[net.Conn]
	failMu     sync.Mutex
	failing    bool
	newConns   chan net.Conn
}

func newPipeLoginServer(t *testing.T, runID, serverName string) *pipeServer {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	s := &pipeServer{
		logins:     make(chan msg.Login, 4),
		serverName: serverName,
		newConns:   make(chan net.Conn, 4),
	}
	s.current.Store(&clientConn)
	go func() {
		for {
			rw := msg.NewV1ReadWriter(serverConn)
			for {
				var login msg.Login
				if err := rw.ReadMsgInto(&login); err != nil {
					break
				}
				s.logins <- login
				if err := rw.WriteMsg(&msg.LoginResp{RunID: runID}); err != nil {
					return
				}
			}
			select {
			case serverConn = <-s.newConns:
			default:
				return
			}
		}
	}()
	t.Cleanup(func() { _ = serverConn.Close() })
	return s
}

func (s *pipeServer) connector() Connector {
	return &pipeConnector{server: s}
}

type pipeConnector struct {
	server *pipeServer
}

func (c *pipeConnector) Open() error { return nil }

func (c *pipeConnector) Connect() (net.Conn, error) {
	c.server.failMu.Lock()
	failing := c.server.failing
	c.server.failMu.Unlock()
	if failing {
		return nil, net.ErrClosed
	}
	conn := c.server.current.Load()
	if conn == nil {
		return c.server.addConn()
	}
	return *conn, nil
}

func (s *pipeServer) addConn() (net.Conn, error) {
	clientConn, serverConn := net.Pipe()
	s.current.Store(&clientConn)
	s.newConns <- serverConn
	return clientConn, nil
}

func (c *pipeConnector) Close() error { return nil }

func (s *pipeServer) setFailing(failing bool) {
	s.failMu.Lock()
	defer s.failMu.Unlock()
	s.failing = failing
}

func (s *pipeServer) waitLogin(t *testing.T) msg.Login {
	t.Helper()
	select {
	case login := <-s.logins:
		return login
	case <-time.After(3 * time.Second):
		t.Fatal("waiting for login timed out")
		return msg.Login{}
	}
}

func isControlClosed(ctl *Control) bool {
	select {
	case <-ctl.Done():
		return true
	default:
		return false
	}
}

func TestServiceFailsOverToBackupServer(t *testing.T) {
	primary := newPipeLoginServer(t, "primary-run", "primary")
	backup := newPipeLoginServer(t, "backup-run", "backup")
	connectors := map[string]Connector{
		"primary": primary.connector(),
		"backup":  backup.connector(),
	}

	svr, err := NewService(ServiceOptions{
		Common: &v1.ClientCommonConfig{
			LoginFailExit: new(false),
			Servers: []v1.ClientServerEndpoint{
				{Name: "primary", Addr: "primary", Port: 7000},
				{Name: "backup", Addr: "backup", Port: 7000},
			},
		},
		ConfigSourceAggregator: source.NewAggregator(source.NewConfigSource()),
		ConnectorCreator: func(_ context.Context, cfg *v1.ClientCommonConfig) Connector {
			return connectors[cfg.ServerAddr]
		},
	})
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runDone := make(chan struct{})
	go func() { _ = svr.Run(ctx); close(runDone) }()

	primaryLogin := primary.waitLogin(t)
	require.Empty(t, primaryLogin.RunID)
	require.Equal(t, "primary", primaryLogin.ServerName)
	require.Eventually(t, func() bool {
		svr.ctlMu.RLock()
		defer svr.ctlMu.RUnlock()
		return svr.ctl != nil && svr.ctl.sessionCtx.ServerName == "primary"
	}, 3*time.Second, time.Millisecond)

	svr.ctlMu.RLock()
	primaryControl := svr.ctl
	svr.ctlMu.RUnlock()
	require.NotNil(t, primaryControl)
	require.NoError(t, primaryControl.Close())
	backupLogin := backup.waitLogin(t)
	require.Equal(t, "primary-run", backupLogin.RunID)
	require.Equal(t, "backup", backupLogin.ServerName)

	require.Eventually(t, func() bool {
		svr.ctlMu.RLock()
		defer svr.ctlMu.RUnlock()
		return svr.ctl != nil && svr.ctl.sessionCtx.ServerName == "backup"
	}, 3*time.Second, time.Millisecond)
	require.Len(t, primary.logins, 1)
	require.Len(t, backup.logins, 1)

	svr.activeServerMu.Lock()
	active := svr.activeServer
	svr.activeServerMu.Unlock()
	require.Equal(t, 1, active)
	time.Sleep(200 * time.Millisecond)
	svr.ctlMu.RLock()
	activeControl := svr.ctl
	svr.ctlMu.RUnlock()
	require.Equal(t, "backup", activeControl.sessionCtx.ServerName)
	require.Same(t, activeControl, svr.ctl)
	require.NotSame(t, primaryControl, activeControl)
	require.True(t, isControlClosed(primaryControl))

	cancel()
	select {
	case <-runDone:
	case <-time.After(3 * time.Second):
		t.Fatal("service did not stop")
	}
}

func TestServiceAutoSwitchBackToPrimaryServer(t *testing.T) {
	primary := newPipeLoginServer(t, "primary-run", "primary")
	backup := newPipeLoginServer(t, "backup-run", "backup")
	connectors := map[string]Connector{
		"primary": primary.connector(),
		"backup":  backup.connector(),
	}

	svr, err := NewService(ServiceOptions{
		Common: &v1.ClientCommonConfig{
			LoginFailExit: new(false),
			Servers: []v1.ClientServerEndpoint{
				{Name: "primary", Addr: "primary", Port: 7000},
				{Name: "backup", Addr: "backup", Port: 7000},
			},
			ServerFailover: v1.ClientServerFailoverConfig{
				AutoSwitchBack: new(true),
				CheckInterval:  1,
			},
		},
		ConfigSourceAggregator: source.NewAggregator(source.NewConfigSource()),
		ConnectorCreator: func(_ context.Context, cfg *v1.ClientCommonConfig) Connector {
			return connectors[cfg.ServerAddr]
		},
	})
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runDone := make(chan struct{})
	go func() { _ = svr.Run(ctx); close(runDone) }()

	primary.waitLogin(t)
	svr.ctlMu.RLock()
	primaryControl := svr.ctl
	svr.ctlMu.RUnlock()
	// Fail the control attempt and early recovery probes. The successful probe
	// succeeds and triggers a controlled switch back.
	primary.setFailing(true)
	require.NoError(t, primaryControl.Close())
	backupLogin := backup.waitLogin(t)
	require.Equal(t, "backup", backupLogin.ServerName)
	primary.setFailing(false)
	_, err = primary.addConn()
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		svr.ctlMu.RLock()
		defer svr.ctlMu.RUnlock()
		return svr.ctl != nil && svr.ctl.sessionCtx.ServerName == "primary"
	}, 5*time.Second, 10*time.Millisecond)

	require.Eventually(t, func() bool {
		select {
		case login := <-primary.logins:
			require.Empty(t, login.RunID)
			require.Equal(t, "primary", login.ServerName)
			return true
		default:
			return false
		}
	}, 5*time.Second, 10*time.Millisecond)

	cancel()
	select {
	case <-runDone:
	case <-time.After(3 * time.Second):
		t.Fatal("service did not stop")
	}
}
