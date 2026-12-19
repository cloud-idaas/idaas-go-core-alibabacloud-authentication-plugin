// Copyright 2026 Alibaba Cloud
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

package alibabacloud

import (
	"runtime/debug"
	"strings"
)

const pluginModulePath = "github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin"

// Inject through -ldflags for source builds; installed modules use build metadata.
var pluginVersion = "0.0.0-dev"

func isUnstampedPluginVersion(v string) bool {
	v = strings.TrimSpace(v)
	return v == "" || v == "0.0.0-dev" || v == "(devel)" || v == "unknown"
}

func resolvePluginVersion() string {
	if v := strings.TrimSpace(pluginVersion); !isUnstampedPluginVersion(v) {
		return v
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		modules := append([]*debug.Module{&info.Main}, info.Deps...)
		for _, module := range modules {
			if module != nil && module.Path == pluginModulePath {
				if module.Replace != nil {
					module = module.Replace
				}
				if v := strings.TrimSpace(module.Version); !isUnstampedPluginVersion(v) {
					return v
				}
			}
		}
	}
	return "unknown"
}
