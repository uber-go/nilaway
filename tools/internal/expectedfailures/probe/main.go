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

// The runner builds this file against each analyzer revision. Do not add sibling imports.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.uber.org/nilaway"
	"go.uber.org/nilaway/config"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/checker"
	"golang.org/x/tools/go/packages"
)

type observed struct {
	ID     string
	SHA256 string
	Lines  []int
}

const prefix = "go.uber.org/xfail/"

func observe(root string, ids []string) ([]observed, error) {
	for key, value := range map[string]string{
		config.PrettyPrintFlag: "false", config.GroupErrorMessagesFlag: "false", config.IncludePkgsFlag: prefix,
	} {
		if err := config.Analyzer.Flags.Set(key, value); err != nil {
			return nil, err
		}
	}

	paths := make([]string, 0, len(ids))
	expected := make(map[string]string)
	for _, id := range ids {
		paths = append(paths, prefix+id)
		expected[prefix+id] = filepath.Join(root, "src", prefix, id, "case.go")
	}

	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.LoadAllSyntax, Dir: root,
		Env: append(os.Environ(), "GOPATH="+root, "GOENV=off", "GO111MODULE=off", "GOWORK=off", "GOFLAGS=", "GOPACKAGESDRIVER=off", "CGO_ENABLED=0"),
	}, paths...)
	if err != nil {
		return nil, err
	}

	if count := packages.PrintErrors(pkgs); count != 0 {
		return nil, fmt.Errorf("package loading produced %d errors", count)
	}

	graph, err := checker.Analyze([]*analysis.Analyzer{nilaway.Analyzer}, pkgs, nil)
	if err != nil {
		return nil, err
	}

	if len(graph.Roots) != len(expected) {
		return nil, fmt.Errorf("expected %d analysis roots, got %d", len(expected), len(graph.Roots))
	}

	for action := range graph.All() {
		if action.Err != nil {
			return nil, action.Err
		}

		for _, d := range action.Diagnostics {
			if err := validateDiagnostic(action.Analyzer, d); err != nil {
				return nil, err
			}
		}
	}

	result := make([]observed, 0, len(expected))
	for _, action := range graph.Roots {
		pkg := action.Package
		path := expected[pkg.PkgPath]
		if path == "" || len(pkg.CompiledGoFiles) != 1 || pkg.CompiledGoFiles[0] != path || len(pkg.Syntax) != 1 {
			return nil, fmt.Errorf("unexpected source set for %s", pkg.PkgPath)
		}

		delete(expected, pkg.PkgPath)
		source, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}

		o := observed{ID: strings.TrimPrefix(pkg.PkgPath, prefix), SHA256: fmt.Sprintf("%x", sha256.Sum256(source)), Lines: []int{}}
		for _, d := range action.Diagnostics {
			pos := pkg.Fset.PositionFor(d.Pos, false)
			if !pos.IsValid() || pos.Filename != path {
				return nil, fmt.Errorf("unexpected diagnostic position in %s", pkg.PkgPath)
			}

			o.Lines = append(o.Lines, pos.Line)
		}

		result = append(result, o)
	}

	return result, nil
}

func validateDiagnostic(analyzer *analysis.Analyzer, d analysis.Diagnostic) error {
	if analyzer != nilaway.Analyzer || !strings.HasPrefix(d.Message, "Potential nil panic detected.") {
		return fmt.Errorf("unexpected analyzer diagnostic: %s", d.Message)
	}

	return nil
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: probe CORPUS_ROOT ISSUE_ID…")
		os.Exit(2)
	}

	result, err := observe(os.Args[1], os.Args[2:])
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(struct {
			Version int
			Cases   []observed
		}{1, result})
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}
