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

// Inject through -ldflags for source builds; installed modules use build metadata.
var pluginVersion = "0.0.0-dev"

func resolvePluginVersion() string {
	if pluginVersion != "" && pluginVersion != "0.0.0-dev" {
		return pluginVersion
	}
	const path = "github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin"
	if info, ok := debug.ReadBuildInfo(); ok {
		modules := append([]*debug.Module{&info.Main}, info.Deps...)
		for _, module := range modules {
			if module.Path == path {
				if module.Replace != nil {
					module = module.Replace
				}
				if v := strings.TrimSpace(module.Version); v != "" && v != "(devel)" {
					return v
				}
			}
		}
	}
	return "0.0.0-dev"
}
