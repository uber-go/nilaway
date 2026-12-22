//  Copyright (c) 2026 Uber Technologies, Inc.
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

package project

import (
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed .golangci.yaml
var golangCIConfig []byte

//go:embed .custom-gcl.template.yaml
var customGCLTemplate string

func (p *Workspace) prepareTools(repoRoot string) error {
	for _, dir := range []string{p.GoVetCache, p.GoVetTemp} {
		if err := os.Mkdir(dir, 0755); err != nil {
			return fmt.Errorf("create temporary Go directory %q: %w", dir, err)
		}
	}

	// Build NilAway once for both standalone and go vet, and install the
	// pinned golangci-lint used to build the custom binary.
	cmd := exec.Command("make", "build", "install-golangci-lint")
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build integration test tools: %w\n%s", err, out)
	}
	return p.prepareGolangCILint(repoRoot)
}

func (p *Workspace) prepareGolangCILint(repoRoot string) error {
	if err := os.WriteFile(filepath.Join(p.ModuleDir, ".golangci.yaml"), golangCIConfig, 0644); err != nil {
		return fmt.Errorf("write .golangci.yaml: %w", err)
	}
	version, err := os.ReadFile(filepath.Join(repoRoot, ".golangci.version"))
	if err != nil {
		return fmt.Errorf("read .golangci.version: %w", err)
	}
	values := map[string]string{
		"GCLVersion":  "v" + strings.TrimSpace(string(version)),
		"NilAwayPath": repoRoot,
	}
	if err := writeTemplate(filepath.Join(p.Root, ".custom-gcl.yaml"), customGCLTemplate, values); err != nil {
		return err
	}

	cmd := exec.Command(filepath.Join(repoRoot, "bin", "golangci-lint"), "custom")
	cmd.Dir = p.Root
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build custom golangci-lint: %w\n%s", err, out)
	}
	return nil
}
