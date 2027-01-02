//  Copyright (c) 2027 Uber Technologies, Inc.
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

package assertiontree

import (
	"go/ast"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/cfg"
)

func TestBlockNodes(t *testing.T) {
	t.Parallel()

	before, after := ast.NewIdent("before"), ast.NewIdent("after")
	first, second := &ast.AssignStmt{}, &ast.AssignStmt{}
	body := &ast.BlockStmt{List: []ast.Stmt{first, second}}
	block := &cfg.Block{Nodes: []ast.Node{before, body, after}}
	want := []ast.Node{before, first, second, after}

	// Stopping at either a normal node or a closure assignment must stop
	// the whole traversal, even when there are more nodes in the block.
	for i, stop := range want {
		count := 0
		for node := range blockNodes(block) {
			require.Same(t, want[count], node)
			count++
			if node == stop {
				break
			}
		}
		require.Equal(t, i+1, count)
	}
}

func TestBackpropClosureBodyError(t *testing.T) {
	t.Parallel()

	// Errors in a shared body must reach the caller, starting with the
	// last statement in execution order.
	root := newRootAssertionNode(nil, FunctionContext{nilAssumptions: &nilAssumptions{}})
	body := &ast.BlockStmt{List: []ast.Stmt{&ast.IfStmt{}, &ast.BadStmt{}}}
	require.ErrorContains(t, backpropAcrossNode(root, body), "*ast.BadStmt")
}
