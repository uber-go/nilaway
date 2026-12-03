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

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/nilaway"
	"golang.org/x/tools/go/analysis"
)

func TestValidateDiagnostic(t *testing.T) {
	t.Parallel()
	for _, message := range []string{"INTERNAL ERROR(s): analysis failed", "INTERNAL PANIC: analysis panicked", "unrecognized diagnostic"} {
		require.ErrorContains(t, validateDiagnostic(nilaway.Analyzer, analysis.Diagnostic{Pos: 1, Message: message}), message)
	}
}

func TestObserve(t *testing.T) { //nolint:paralleltest // observe mutates global config.Analyzer.Flags.
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for id, source := range map[string]string{
		"issue1": "package issue1\nfunc f() { var p *int; _ = *p }\n",
		"issue2": "package issue2\nfunc f() { p := new(int); _ = *p }\n",
		"issue3": "package issue3\nfunc f() { _ = notDefined }\n",
	} {
		dir := filepath.Join(root, "src", prefix, id)
		require.NoError(t, os.MkdirAll(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "case.go"), []byte(source), 0o600))
	}

	results, err := observe(root, []string{"issue1", "issue2"})
	require.NoError(t, err)
	byID := make(map[string][]int)
	for _, result := range results {
		require.Len(t, result.SHA256, 64)
		byID[result.ID] = result.Lines
	}

	require.Equal(t, map[string][]int{"issue1": {2}, "issue2": {}}, byID)
	for _, id := range []string{"issue3", "issue4"} {
		result, err := observe(root, []string{id})
		require.ErrorContains(t, err, "package loading")
		require.Nil(t, result)
	}
}
