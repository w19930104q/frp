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

package audit

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
)

// HTTPRule maps an HTTP request to a normalized audit event.
type HTTPRule struct {
	Method string
	// Pattern uses "/api/proxies/{name}" style segments. A segment wrapped in
	// braces is a path parameter.
	Pattern string
	Action  Action
	// FailureAction optionally replaces Action when the downstream response
	// is an error status.
	FailureAction Action

	ObjectType string
	// ObjectID is a static object identifier. Path or query parameters can
	// override it.
	ObjectID string
	// ObjectParam is the path parameter used as ObjectID.
	ObjectParam string
	// ObjectQueryParam is the query parameter used as ObjectID.
	ObjectQueryParam string
	// QueryMatch requires all listed query parameters to equal the request.
	QueryMatch map[string]string
	// BodyNameField reads a top-level "name" field from a JSON request body.
	BodyNameField string
	// CaptureBody makes the middleware buffer and restore the request body.
	CaptureBody bool
	// HashBody records a SHA-256 digest and size instead of the body itself.
	HashBody bool
	// Detail is called after the response and may add non-sensitive context.
	Detail func(r *http.Request, body []byte, status int) map[string]any
}

// HTTPMiddleware records matched management requests. It is intended to run
// outside the authentication and request-logging middleware so rejected
// authentication and failed operations are also visible.
type HTTPMiddleware struct {
	Store *Store
	Rules []HTTPRule
}

// Wrap returns an http.Handler that records matched requests after the
// downstream handler completes.
func (m *HTTPMiddleware) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rule := matchHTTPRule(r, m.Rules)
		if rule == nil || m.Store == nil {
			next.ServeHTTP(w, r)
			return
		}

		var body []byte
		if rule.CaptureBody || rule.HashBody || rule.Detail != nil {
			// The body is only used for small metadata/digests and is restored
			// for the downstream handler. Do not truncate it here.
			body, _ = io.ReadAll(r.Body)
			_ = r.Body.Close()
			r.Body = io.NopCloser(bytes.NewReader(body))
			r.ContentLength = int64(len(body))
			r.GetBody = func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(body)), nil
			}
		}

		rw := &statusResponseWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rw, r)

		event := Event{
			Action:     string(rule.Action),
			ObjectType: rule.ObjectType,
			ObjectID:   rule.ObjectID,
			Result:     string(ResultSuccess),
			StatusCode: rw.status,
			IP:         ClientIP(r),
			UserAgent:  r.UserAgent(),
			Detail:     map[string]any{},
		}
		if user, _, ok := r.BasicAuth(); ok {
			event.Operator = user
		}
		if event.Operator == "" {
			event.Operator = "anonymous"
		}
		if rw.status >= http.StatusBadRequest {
			event.Result = string(ResultFailure)
			if rule.FailureAction != "" {
				event.Action = string(rule.FailureAction)
			}
		}
		if rule.ObjectParam != "" {
			event.ObjectID = PathParam(r.URL.Path, rule.Pattern, rule.ObjectParam)
		}
		if rule.ObjectQueryParam != "" {
			event.ObjectID = r.URL.Query().Get(rule.ObjectQueryParam)
		}
		if rule.BodyNameField != "" && len(body) > 0 {
			var meta struct {
				Name string `json:"name"`
				Type string `json:"type"`
			}
			if err := json.Unmarshal(body, &meta); err == nil {
				if event.ObjectID == "" {
					event.ObjectID = meta.Name
				}
				if event.ObjectType == "" && meta.Type != "" {
					event.ObjectType = meta.Type
				}
			}
		}
		if rule.HashBody && len(body) > 0 {
			sum := sha256.Sum256(body)
			event.Detail["bodySha256"] = hex.EncodeToString(sum[:])
			event.Detail["bodyBytes"] = len(body)
		}
		if rule.Detail != nil {
			for key, value := range rule.Detail(r, body, rw.status) {
				event.Detail[key] = value
			}
		}
		if len(event.Detail) == 0 {
			event.Detail = nil
		}
		m.Store.Record(event)
	})
}

type statusResponseWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusResponseWriter) WriteHeader(statusCode int) {
	w.status = statusCode
	w.ResponseWriter.WriteHeader(statusCode)
}

// ClientIP returns the request remote address without a port. It honors the
// common forwarding headers only when the direct peer is loopback, matching a
// dashboard placed behind a local reverse proxy.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if host == "127.0.0.1" || host == "::1" {
		if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); forwarded != "" {
			parts := strings.Split(forwarded, ",")
			return strings.TrimSpace(parts[0])
		}
		if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
			return realIP
		}
	}
	return host
}

// PathParam extracts a named segment from a path matched against a rule pattern.
func PathParam(path, pattern, name string) string {
	pathParts := splitPath(path)
	patternParts := splitPath(pattern)
	for i, part := range patternParts {
		if len(part) > 1 && part[0] == '{' && part[len(part)-1] == '}' {
			if part[1:len(part)-1] == name && i < len(pathParts) {
				return pathParts[i]
			}
		}
	}
	return ""
}

func matchHTTPRule(r *http.Request, rules []HTTPRule) *HTTPRule {
	for i := range rules {
		rule := &rules[i]
		if !strings.EqualFold(rule.Method, r.Method) {
			continue
		}
		if matchPathPattern(r.URL.Path, rule.Pattern) && matchQuery(r, rule.QueryMatch) {
			return rule
		}
	}
	return nil
}

func matchQuery(r *http.Request, required map[string]string) bool {
	for key, want := range required {
		if r.URL.Query().Get(key) != want {
			return false
		}
	}
	return true
}

func matchPathPattern(path, pattern string) bool {
	pathParts := splitPath(path)
	patternParts := splitPath(pattern)
	if len(pathParts) != len(patternParts) {
		return false
	}
	for i, patternPart := range patternParts {
		if len(patternPart) > 1 && patternPart[0] == '{' && patternPart[len(patternPart)-1] == '}' {
			if pathParts[i] == "" {
				return false
			}
			continue
		}
		if patternPart != pathParts[i] {
			return false
		}
	}
	return true
}

func splitPath(path string) []string {
	path = strings.TrimPrefix(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}
