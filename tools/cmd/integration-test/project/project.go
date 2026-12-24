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

// Package project prepares the shared workspace for NilAway's integration tests.
package project

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"text/template"

	"golang.org/x/mod/modfile"
)

//go:embed go.mod.template
var goModTemplate string

// Workspace holds the paths the drivers use to analyze the same copy of the corpus.
type Workspace struct {
	Root         string // Temporary directory owned by this workspace.
	ModuleDir    string // Go module containing the test corpus.
	NilAway      string // Binary shared by the standalone and go vet drivers.
	GolangCILint string // Custom golangci-lint binary with the NilAway plugin.
	GoVetCache   string // Isolated GOCACHE for go vet.
	GoVetTemp    string // Isolated GOTMPDIR for go vet.
}

// Prepare creates a test workspace and builds the tools needed by the drivers.
// The caller must call Cleanup when finished with the workspace.
func Prepare(repoRoot string) (*Workspace, error) {
	root, err := os.MkdirTemp("", "nilaway-integration-test")
	if err != nil {
		return nil, fmt.Errorf("create temporary workspace: %w", err)
	}
	p := &Workspace{
		Root:         root,
		ModuleDir:    filepath.Join(root, "go.uber.org"),
		NilAway:      filepath.Join(repoRoot, "bin", "nilaway"),
		GolangCILint: filepath.Join(root, "custom-gcl"),
		GoVetCache:   filepath.Join(root, "go-vet-cache"),
		GoVetTemp:    filepath.Join(root, "go-vet-tmp"),
	}
	if err := p.prepareModules(repoRoot); err != nil {
		return nil, errors.Join(err, p.Cleanup())
	}
	if err := p.prepareTools(repoRoot); err != nil {
		return nil, errors.Join(err, p.Cleanup())
	}
	if err := p.prepareBazel(repoRoot); err != nil {
		return nil, errors.Join(err, p.Cleanup())
	}
	return p, nil
}

// Cleanup removes the workspace and all temporary files produced by the drivers.
func (p *Workspace) Cleanup() error {
	return errors.Join(p.cleanBazel(), os.RemoveAll(p.Root))
}

func (p *Workspace) prepareModules(repoRoot string) error {
	stubsDir := filepath.Join(p.Root, "stubs")
	src := filepath.Join(repoRoot, "testdata", "src")
	if err := os.CopyFS(p.ModuleDir, os.DirFS(filepath.Join(src, "go.uber.org"))); err != nil {
		return fmt.Errorf("copy go.uber.org test corpus: %w", err)
	}
	if err := os.CopyFS(stubsDir, os.DirFS(filepath.Join(src, "stubs"))); err != nil {
		return fmt.Errorf("copy test stubs: %w", err)
	}

	goVersion, err := repositoryGoVersion(repoRoot)
	if err != nil {
		return err
	}
	values := map[string]string{"GoVersion": goVersion}
	if err := writeTemplate(filepath.Join(p.ModuleDir, "go.mod"), goModTemplate, values); err != nil {
		return err
	}
	stubsGoMod := fmt.Sprintf("module stubs\n\ngo %s\n", goVersion)
	if err := os.WriteFile(filepath.Join(stubsDir, "go.mod"), []byte(stubsGoMod), 0644); err != nil {
		return fmt.Errorf("write stubs go.mod: %w", err)
	}
	return nil
}

func writeTemplate(path, text string, values map[string]string) error {
	tmpl, err := template.New(filepath.Base(path)).Parse(text)
	if err != nil {
		return fmt.Errorf("parse template for %q: %w", path, err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, values); err != nil {
		return fmt.Errorf("execute template for %q: %w", path, err)
	}
	return os.WriteFile(path, buf.Bytes(), 0644)
}

// repositoryGoVersion returns the Go version declared by the repository's go.mod.
func repositoryGoVersion(repoRoot string) (string, error) {
	path := filepath.Join(repoRoot, "go.mod")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read repository go.mod: %w", err)
	}
	file, err := modfile.Parse(path, data, nil)
	if err != nil {
		return "", fmt.Errorf("parse repository go.mod: %w", err)
	}
	if file.Go == nil {
		return "", errors.New("repository go.mod has no go directive")
	}
	return file.Go.Version, nil
}
