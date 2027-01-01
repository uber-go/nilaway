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
	"golang.org/x/tools/go/types/typeutil"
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
// The CFG has no edge out of a `panic` call, so we append the nodes that the function literal
// executes after the panic, followed by a bare return, since the function then returns the current
// values of its named results.
//
// We only handle explicit calls to `panic`: almost any other statement may panic too, and
// modeling all of them would lead to many false positives. For the same reason, we skip functions
// where we cannot tell the values of the results after the recovery (see recoveringDefer and
// recoveryNodes).
func (p *Preprocessor) inlineRecoveringDefer(graph *cfg.CFG, funcDecl *ast.FuncDecl) {
	results := p.namedResults(funcDecl)
	if len(results) == 0 {
		return
	}
	deferStmt, funcLit := p.recoveringDefer(graph, results)
	if deferStmt == nil || funcLit == nil {
		return
	}
	nodes := p.recoveryNodes(funcLit)
	if len(nodes) == 0 {
		return
	}

	// Only the panics that happen after the function literal is deferred are recovered.
	beforeDefer := reachableWithout(graph, deferStmt)
	for _, block := range graph.Blocks {
		if block.Live && !beforeDefer[block] && p.endsWithPanic(block) {
			block.Nodes = append(block.Nodes, nodes...)
		}
	}
}

// recoveryNodes returns the nodes that the deferred function literal executes after a panic, with
// its return replaced by a bare return of the enclosing function. It returns nil if the function
// literal does not recover from the panic or panics again, or if we cannot tell what it executes:
//   - it branches on anything other than whether `recover` returned nil,
//   - it calls `recover` more than once, or as part of a larger expression, or
//   - it defers other calls.
func (p *Preprocessor) recoveryNodes(funcLit *ast.FuncLit) []ast.Node {
	cfgs := p.pass.ResultOf[ctrlflow.Analyzer].(*ctrlflow.CFGs)
	// Preprocess the CFG to have the nil checks in the canonical `x == nil` form.
	graph := p.CFG(cfgs.FuncLit(funcLit), &ast.FuncDecl{Name: ast.NewIdent("_"), Type: funcLit.Type, Body: funcLit.Body})

	var nodes []ast.Node
	recovers := false
	visited := make(map[*cfg.Block]bool)
	for block := graph.Blocks[0]; !visited[block]; {
		visited[block] = true
		for _, node := range block.Nodes {
			if _, ok := node.(*ast.DeferStmt); ok || p.callsNoReturn(node) {
				return nil
			}
			if p.callsRecover(node) {
				if recovers || !p.usesRecoverDirectly(node) {
					return nil
				}
				recovers = true
			}
		}
		nodes = append(nodes, block.Nodes...)

		if ret := block.Return(); ret != nil {
			if !recovers {
				return nil
			}
			nodes[len(nodes)-1] = &ast.ReturnStmt{Return: ret.Return}
			return nodes
		}

		switch {
		case len(block.Succs) == 1:
			block = block.Succs[0]
		case len(block.Succs) == 2 && p.endsWithRecoverNilCheck(block):
			// `recover` never returns nil after a panic, so the false branch is taken.
			block = block.Succs[1]
		default:
			return nil
		}
	}
	return nil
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

// callsNoReturn returns true if the node contains a call to a function that never returns. The CFG
// only ends a block at such a call if it is a statement by itself, e.g., not for `_ = f()`.
func (p *Preprocessor) callsNoReturn(node ast.Node) bool {
	cfgs := p.pass.ResultOf[ctrlflow.Analyzer].(*ctrlflow.CFGs)
	found := false
	ast.Inspect(node, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			if lit, ok := ast.Unparen(n.Fun).(*ast.FuncLit); ok {
				found = found || cfgs.FuncLit(lit).NoReturn()
			} else if fn := typeutil.StaticCallee(p.pass.TypesInfo, n); fn != nil {
				found = found || cfgs.NoReturn(fn)
			}
		}
		return !found
	})
	return found
}

// usesRecoverDirectly returns true if the node is `recover()`, `x = recover()` or a comparison with
// `recover()` as the left operand, i.e., if executing the node always calls `recover`.
func (p *Preprocessor) usesRecoverDirectly(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.ExprStmt:
		return p.isBuiltinCall(n.X, typeshelper.BuiltinRecover)
	case *ast.AssignStmt:
		return len(n.Rhs) == 1 && p.isBuiltinCall(n.Rhs[0], typeshelper.BuiltinRecover)
	case *ast.BinaryExpr:
		return p.isBuiltinCall(n.X, typeshelper.BuiltinRecover)
	}
	return false
}

// endsWithRecoverNilCheck returns true if the last node of the block is `recover() == nil`, or
// `x == nil` right after `x := recover()`.
func (p *Preprocessor) endsWithRecoverNilCheck(block *cfg.Block) bool {
	n := len(block.Nodes)
	if n == 0 {
		return false
	}
	cond, ok := block.Nodes[n-1].(*ast.BinaryExpr)
	if !ok || cond.Op != token.EQL || !asthelper.IsLiteral(cond.Y, "nil") {
		return false
	}
	if p.usesRecoverDirectly(cond) {
		return true
	}

	ident, ok := ast.Unparen(cond.X).(*ast.Ident)
	if !ok || n < 2 {
		return false
	}
	assign, ok := block.Nodes[n-2].(*ast.AssignStmt)
	if !ok || len(assign.Lhs) != 1 || !p.usesRecoverDirectly(assign) {
		return false
	}
	lhs, ok := assign.Lhs[0].(*ast.Ident)
	return ok && p.pass.TypesInfo.ObjectOf(lhs) == p.pass.TypesInfo.ObjectOf(ident)
}

// isBuiltinCall returns true if the expression is a call to the given builtin function.
func (p *Preprocessor) isBuiltinCall(expr ast.Expr, builtin types.Object) bool {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	return ok && typeutil.Callee(p.pass.TypesInfo, call) == builtin
}

// reachableWithout returns the blocks that are reachable from the entry block without going
// through the block that contains the given node.
func reachableWithout(graph *cfg.CFG, node ast.Node) map[*cfg.Block]bool {
	reachable := make(map[*cfg.Block]bool)
	stack := []*cfg.Block{graph.Blocks[0]}
	for len(stack) > 0 {
		block := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if reachable[block] || slices.Contains(block.Nodes, node) {
			continue
		}
		reachable[block] = true
		stack = append(stack, block.Succs...)
	}
	return reachable
}
