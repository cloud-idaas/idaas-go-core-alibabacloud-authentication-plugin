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
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestIntegrationRunnerPassesConfigAndDisablesCache(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("integration runner requires bash")
	}
	dir := t.TempDir()
	configFile := filepath.Join(dir, "custom config.json")
	capture := filepath.Join(dir, "capture")
	configJSON := `{"openApiEndpoint":"synthetic-endpoint","extra":"synthetic-private-config"}`
	if err := os.WriteFile(configFile, []byte(configJSON), 0600); err != nil {
		t.Fatal(err)
	}
	// Capture the child environment without invoking Go or a cloud service.
	stub := "#!/bin/sh\nprintf '%s\\n' \"$IDAAS_CONFIG_FILE\" \"$@\" > \"$RUNNER_CAPTURE_FILE\"\n"
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("RUNNER_CAPTURE_FILE", capture)
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", "synthetic-id")
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", "synthetic-secret")
	for _, mode := range []string{"argument", "environment"} {
		t.Run(mode, func(t *testing.T) {
			args := []string{"./run_integration_test.sh"}
			if mode == "argument" {
				t.Setenv("IDAAS_CONFIG_FILE", "ignored.json")
				args = append(args, configFile)
			} else {
				t.Setenv("IDAAS_CONFIG_FILE", configFile)
			}
			output, err := exec.Command("bash", args...).CombinedOutput()
			if err != nil {
				t.Fatal("synthetic integration runner failed")
			}
			for _, value := range []string{"synthetic-endpoint", "synthetic-private-config", configFile} {
				if strings.Contains(string(output), value) {
					t.Fatal("runner logged a configuration value or path")
				}
			}
			data, err := os.ReadFile(capture)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(string(data), "\n")
			if lines[0] != configFile || !strings.Contains(string(data), "\n-count=1\n") {
				t.Fatal("runner lost explicit config path or allowed cached integration results")
			}
		})
	}
}
