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

package vhost

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fatedier/frp/pkg/util/connlimit"
)

func TestHTTPReverseProxyReturns503WhenConnectionLimitReached(t *testing.T) {
	rp := NewHTTPReverseProxy(HTTPReverseProxyOptions{}, NewRouters())
	require.NoError(t, rp.Register(RouteConfig{
		Domain: "limited.example.com",
		CreateConnFn: func(string) (net.Conn, error) {
			return nil, connlimit.ErrLimitExceeded
		},
	}))

	req := httptest.NewRequest(http.MethodGet, "http://limited.example.com/path", nil)
	rec := httptest.NewRecorder()
	rp.ServeHTTP(rec, req)

	resp := rec.Result()
	defer resp.Body.Close()
	require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	require.Equal(t, "1", resp.Header.Get("Retry-After"))
	require.Contains(t, rec.Body.String(), "maximum concurrent connections exceeded")
}

func TestLimitExceededResponse(t *testing.T) {
	resp := LimitExceededResponse()
	defer resp.Body.Close()
	require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	require.Equal(t, "text/plain; charset=utf-8", resp.Header.Get("Content-Type"))
}
