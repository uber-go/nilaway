//  Copyright (c) 2025 Uber Technologies, Inc.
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

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"go.uber.org/nilaway/tools/cmd/integration-test/project"
)

// GolangCILintDriver implements Driver for running NilAway via golangci-lint.
type GolangCILintDriver struct{}

// Run runs NilAway via golangci-lint on the test project and returns the diagnostics.
func (d *GolangCILintDriver) Run(p *project.Workspace) (map[Position][]string, error) {
	// Run the custom-gcl to collect NilAway diagnostics.
	diagnosticFile := filepath.Join(p.Root, "diagnostics.json")
	cmd := exec.Command(
		p.GolangCILint,
		"run",
		"--output.json.path", diagnosticFile,
		"--path-mode", "abs",
		"--max-issues-per-linter=0",
		"--max-same-issues=0",
		"--uniq-by-line=false",
		"./...",
	)
	cmd.Dir = p.ModuleDir
	// golangci-lint exits with status 1 when it finds issues, which is expected.
	var exitErr *exec.ExitError
	if out, err := cmd.CombinedOutput(); err != nil && !(errors.As(err, &exitErr) && exitErr.ExitCode() == 1) {
		return nil, fmt.Errorf("failed to run custom-gcl: %w: %s", err, string(out))
	}

	data, err := os.ReadFile(diagnosticFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read diagnostics file: %w", err)
	}
	return parseGolangCILintOutput(data, p.ModuleDir)
}

func parseGolangCILintOutput(output []byte, dir string) (map[Position][]string, error) {
	if len(output) == 0 {
		return map[Position][]string{}, nil
	}

	var result struct {
		Issues []struct {
			FromLinter string   `json:"FromLinter"`
			Text       string   `json:"Text"`
			Pos        Position `json:"Pos"`
		} `json:"Issues"`
	}

	if err := json.Unmarshal(output, &result); err != nil {
		return nil, fmt.Errorf("failed to parse golangci-lint output: %w", err)
	}

	diagnostics := make(map[Position][]string)
	for _, issue := range result.Issues {
		if issue.FromLinter != "nilaway" {
			continue
		}
		pos, err := PositionInProject(dir, issue.Pos.Filename, issue.Pos.Line)
		if err != nil {
			return nil, err
		}
		diagnostics[pos] = append(diagnostics[pos], issue.Text)
	}

	return diagnostics, nil
}
