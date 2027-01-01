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

package preprocess

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"

	"go.uber.org/nilaway/util/asthelper"
	"go.uber.org/nilaway/util/typeshelper"
	"golang.org/x/tools/go/analysis/passes/ctrlflow"
	"golang.org/x/tools/go/cfg"
)

// inlineRecoveringDefer models the return of a function whose panic is recovered by a deferred
// function literal. For example, `f` below returns `nil, err` after the panic:
//
//	func f() (p *T, err error) {
//	    defer func() {
//	        if recover() != nil {
//	            err = errors.New("failed")
//	        }
//	    }()
//	    panic("failed")
//	}
//
// The CFG has no edge out of a `panic` call, so we append the CFG of the function literal to the
// graph and link the panicking blocks to it. The return statements of the function literal are
// replaced with bare returns, since the function then returns the current values of its named
// results. The edges taken only if there was no panic (e.g., `recover() == nil`) are removed.
//
// We only handle explicit calls to `panic`: almost any other statement may panic too, and
// modeling all of them would lead to many false positives. For the same reason, we skip functions
// where we cannot tell the values of the results after the recovery (see recoveringDefer).
func (p *Preprocessor) inlineRecoveringDefer(graph *cfg.CFG, funcDecl *ast.FuncDecl) {
	results := p.namedResults(funcDecl)
	if len(results) == 0 {
		return
	}
	deferStmt, funcLit := p.recoveringDefer(graph, results)
	if deferStmt == nil || funcLit == nil {
		return
	}

	// Find the panics that can only happen after the function literal is deferred.
	beforeDefer := reachableWithout(graph, func(b *cfg.Block) bool {
		return slices.Contains(b.Nodes, ast.Node(deferStmt))
	})
	var panicBlocks []*cfg.Block
	for _, block := range graph.Blocks {
		if block.Live && !beforeDefer[block] && p.endsWithPanic(block) {
			panicBlocks = append(panicBlocks, block)
		}
	}
	if len(panicBlocks) == 0 {
		return
	}

	cfgs := p.pass.ResultOf[ctrlflow.Analyzer].(*ctrlflow.CFGs)
	// The function literal has no results, so this does not inline any deferred function again.
	deferred := p.CFG(cfgs.FuncLit(funcLit), &ast.FuncDecl{Name: funcDecl.Name, Type: funcLit.Type, Body: funcLit.Body})

	// The panic continues if the function literal returns without calling `recover`.
	withoutRecover := reachableWithout(deferred, func(b *cfg.Block) bool {
		return slices.ContainsFunc(b.Nodes, p.callsRecover)
	})
	for block := range withoutRecover {
		if block.Return() != nil {
			return
		}
	}

	p.removeNoPanicEdges(deferred)
	for _, block := range deferred.Blocks {
		if ret := block.Return(); ret != nil {
			block.Nodes[len(block.Nodes)-1] = &ast.ReturnStmt{Return: ret.Return}
		}
		block.Index = int32(len(graph.Blocks))
		graph.Blocks = append(graph.Blocks, block)
	}
	for _, block := range panicBlocks {
		block.Succs = []*cfg.Block{deferred.Blocks[0]}
	}
}

// namedResults returns the objects of the named results of the function, or nil if the function
// does not have any. Blank results are not included.
func (p *Preprocessor) namedResults(funcDecl *ast.FuncDecl) map[types.Object]bool {
	if funcDecl == nil || funcDecl.Type == nil || funcDecl.Type.Results == nil {
		return nil
	}
	results := make(map[types.Object]bool)
	for _, field := range funcDecl.Type.Results.List {
		for _, name := range field.Names {
			if obj := p.pass.TypesInfo.Defs[name]; obj != nil && !asthelper.IsEmptyExpr(name) {
				results[obj] = true
			}
		}
	}
	return results
}

// recoveringDefer returns the only defer statement in the graph that calls a function literal
// containing a direct call to `recover`, along with the function literal. It returns nil if there
// is no such statement, or if we cannot tell the values of the results after the recovery:
//   - more than one deferred function literal calls `recover`,
//   - the function literal has parameters, which we do not bind to the arguments, or
//   - another defer statement refers to the results, so it may modify them.
func (p *Preprocessor) recoveringDefer(graph *cfg.CFG, results map[types.Object]bool) (*ast.DeferStmt, *ast.FuncLit) {
	var (
		recovering *ast.DeferStmt
		funcLit    *ast.FuncLit
		others     []*ast.DeferStmt
	)
	for _, block := range graph.Blocks {
		if !block.Live {
			continue
		}
		for _, node := range block.Nodes {
			deferStmt, ok := node.(*ast.DeferStmt)
			if !ok {
				continue
			}
			lit, ok := ast.Unparen(deferStmt.Call.Fun).(*ast.FuncLit)
			if !ok || !p.callsRecover(lit.Body) {
				others = append(others, deferStmt)
				continue
			}
			if recovering != nil || lit.Type.Params.NumFields() > 0 || lit.Type.Results.NumFields() > 0 {
				return nil, nil
			}
			recovering, funcLit = deferStmt, lit
		}
	}

	for _, other := range others {
		refersToResult := false
		ast.Inspect(other, func(node ast.Node) bool {
			if ident, ok := node.(*ast.Ident); ok && results[p.pass.TypesInfo.Uses[ident]] {
				refersToResult = true
			}
			return !refersToResult
		})
		if refersToResult {
			return nil, nil
		}
	}
	return recovering, funcLit
}

// endsWithPanic returns true if the last node of the block is a call to the builtin `panic`.
func (p *Preprocessor) endsWithPanic(block *cfg.Block) bool {
	if len(block.Nodes) == 0 || len(block.Succs) != 0 {
		return false
	}
	stmt, ok := block.Nodes[len(block.Nodes)-1].(*ast.ExprStmt)
	return ok && p.isBuiltinCall(stmt.X, typeshelper.BuiltinPanic)
}

// callsRecover returns true if the node contains a call to the builtin `recover`. Calls in nested
// function literals are ignored, since `recover` must be called directly by the deferred function.
func (p *Preprocessor) callsRecover(node ast.Node) bool {
	found := false
	ast.Inspect(node, func(node ast.Node) bool {
		if _, ok := node.(*ast.FuncLit); ok {
			return false
		}
		if expr, ok := node.(ast.Expr); ok && p.isBuiltinCall(expr, typeshelper.BuiltinRecover) {
			found = true
		}
		return !found
	})
	return found
}

// isBuiltinCall returns true if the expression is a call to the given builtin function.
func (p *Preprocessor) isBuiltinCall(expr ast.Expr, builtin types.Object) bool {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok {
		return false
	}
	ident, ok := ast.Unparen(call.Fun).(*ast.Ident)
	return ok && p.pass.TypesInfo.Uses[ident] == builtin
}

// removeNoPanicEdges removes the edges that are taken only if `recover` returns nil, which is
// never the case after a panic. The conditions must be in the canonical `x == nil` form, where
// `x` is either the call to `recover` or a variable declared with its result.
func (p *Preprocessor) removeNoPanicEdges(graph *cfg.CFG) {
	recovered := make(map[types.Object]bool)
	for _, block := range graph.Blocks {
		for _, node := range block.Nodes {
			assign, ok := node.(*ast.AssignStmt)
			if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 || !p.isBuiltinCall(assign.Rhs[0], typeshelper.BuiltinRecover) {
				continue
			}
			if ident, ok := assign.Lhs[0].(*ast.Ident); ok {
				if obj := p.pass.TypesInfo.Defs[ident]; obj != nil {
					recovered[obj] = true
				}
			}
		}
	}

	for _, block := range graph.Blocks {
		if len(block.Nodes) == 0 || len(block.Succs) != 2 {
			continue
		}
		cond, ok := block.Nodes[len(block.Nodes)-1].(*ast.BinaryExpr)
		if !ok || cond.Op != token.EQL || !asthelper.IsLiteral(cond.Y, "nil") {
			continue
		}
		x := ast.Unparen(cond.X)
		ident, ok := x.(*ast.Ident)
		if p.isBuiltinCall(x, typeshelper.BuiltinRecover) || (ok && recovered[p.pass.TypesInfo.Uses[ident]]) {
			block.Succs = block.Succs[1:]
		}
	}
}

// reachableWithout returns the blocks that are reachable from the entry block without going
// through any block that satisfies the given predicate.
func reachableWithout(graph *cfg.CFG, pred func(*cfg.Block) bool) map[*cfg.Block]bool {
	reachable := make(map[*cfg.Block]bool)
	stack := []*cfg.Block{graph.Blocks[0]}
	for len(stack) > 0 {
		block := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if reachable[block] || pred(block) {
			continue
		}
		reachable[block] = true
		stack = append(stack, block.Succs...)
	}
	return reachable
}
