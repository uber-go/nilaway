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

package accumulation

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"
	"go.uber.org/nilaway/annotation"
	"go.uber.org/nilaway/assertion"
	"go.uber.org/nilaway/config"
	"go.uber.org/nilaway/util/analysishelper"
	"golang.org/x/tools/go/analysis"
)

// newPassWithSharedFileSet returns a pass for package "target" whose file set also holds a file
// of another package that was parsed first, like the standalone driver does when it loads many
// packages into a single file set.
func newPassWithSharedFileSet(t *testing.T, resultOf map[*analysis.Analyzer]any) *analysis.Pass {
	t.Helper()

	fset := token.NewFileSet()
	_, err := parser.ParseFile(fset, "other/other.go", "package other\n", parser.SkipObjectResolution)
	require.NoError(t, err)
	file, err := parser.ParseFile(fset, "target/target.go", "package target\n", parser.SkipObjectResolution)
	require.NoError(t, err)

	conf, err := config.Analyzer.Run(&analysis.Pass{Analyzer: config.Analyzer})
	require.NoError(t, err)
	resultOf[config.Analyzer] = conf

	return &analysis.Pass{
		Analyzer: Analyzer,
		Fset:     fset,
		Files:    []*ast.File{file},
		Pkg:      types.NewPackage("example.com/target", "target"),
		ResultOf: resultOf,
	}
}

func TestInternalErrorIsReportedInAnalyzedPackage(t *testing.T) {
	t.Parallel()

	pass := newPassWithSharedFileSet(t, map[*analysis.Analyzer]any{
		assertion.Analyzer:  &analysishelper.Result[[]annotation.FullTrigger]{Err: errors.New("boom")},
		annotation.Analyzer: &analysishelper.Result[*annotation.ObservedMap]{},
	})

	r, err := Analyzer.Run(pass)
	require.NoError(t, err)
	diagnostics := r.([]analysis.Diagnostic)
	require.Len(t, diagnostics, 1)
	require.Contains(t, diagnostics[0].Message, "INTERNAL ERROR(s)")
	require.Equal(t, "target/target.go", pass.Fset.Position(diagnostics[0].Pos).Filename)
}

func TestInternalPanicIsReportedInAnalyzedPackage(t *testing.T) {
	t.Parallel()

	// A missing annotation result makes the analyzer panic, which it converts to a diagnostic.
	pass := newPassWithSharedFileSet(t, map[*analysis.Analyzer]any{
		assertion.Analyzer: &analysishelper.Result[[]annotation.FullTrigger]{},
	})

	r, err := Analyzer.Run(pass)
	require.NoError(t, err)
	diagnostics := r.([]analysis.Diagnostic)
	require.Len(t, diagnostics, 1)
	require.Contains(t, diagnostics[0].Message, config.InternalPanicPrefix)
	require.Equal(t, "target/target.go", pass.Fset.Position(diagnostics[0].Pos).Filename)
}

func TestInternalPanicWithoutFiles(t *testing.T) {
	t.Parallel()

	// A missing config result triggers a type assertion panic without a nil dereference.
	r, err := Analyzer.Run(&analysis.Pass{})
	require.NoError(t, err)
	diagnostics := r.([]analysis.Diagnostic)
	require.Len(t, diagnostics, 1)
	require.Contains(t, diagnostics[0].Message, config.InternalPanicPrefix)
	require.Equal(t, token.Pos(1), diagnostics[0].Pos)
}

func TestInternalErrorPosWithoutPass(t *testing.T) {
	t.Parallel()

	require.Equal(t, token.Pos(1), internalErrorPos(analysishelper.NewEnhancedPass(nil)))
}

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}
