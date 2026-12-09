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

package server

import (
	"os"
	"path/filepath"

	"github.com/fatedier/frp/pkg/audit"
	v1 "github.com/fatedier/frp/pkg/config/v1"
)

func newDashboardAuditStore(cfg v1.WebServerConfig, role string) (*audit.Store, error) {
	auditCfg := cfg.Audit
	path := ""
	maxRecords := audit.DefaultMaxRecords
	if auditCfg != nil {
		path = auditCfg.Path
		if auditCfg.MaxRecords > 0 {
			maxRecords = auditCfg.MaxRecords
		}
	}
	if path == "" {
		path = filepath.Join(os.TempDir(), "frp-audit", role+".jsonl")
	}
	return audit.NewStore(audit.Config{
		Path:       path,
		MaxRecords: maxRecords,
	})
}
