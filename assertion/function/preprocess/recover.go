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

package preprocess

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/analysis/passes/ctrlflow"
	"golang.org/x/tools/go/cfg"
	"golang.org/x/tools/go/types/typeutil"
)

// addRecoveryReturns models a recovered panic as the deferred assignments
// followed by a bare return of the enclosing function's named results.
func (p *Preprocessor) addRecoveryReturns(graph *cfg.CFG, decl *ast.FuncDecl) {
	if !hasNamedResult(decl.Type.Results) {
		return
	}

	// A single defer in the entry block is active on every path to a panic.
	// Other defers could change the results or recover first.
	var deferred *ast.DeferStmt
	for _, block := range graph.Blocks {
		if !block.Live {
			continue
		}
		for _, node := range block.Nodes {
			if d, ok := node.(*ast.DeferStmt); ok {
				if deferred != nil || block.Index != 0 {
					return
				}
				deferred = d
			}
		}
	}
	if deferred == nil {
		return
	}
	assignments, ok := p.recoveryAssignments(deferred)
	if !ok {
		return
	}

	for _, block := range graph.Blocks {
		if !block.Live || len(block.Succs) != 0 || len(block.Nodes) == 0 {
			continue
		}
		stmt, ok := block.Nodes[len(block.Nodes)-1].(*ast.ExprStmt)
		if !ok || !p.isBuiltinCall(stmt.X, "panic") {
			continue
		}
		block.Nodes = append(block.Nodes, assignments...)
		block.Nodes = append(block.Nodes, &ast.ReturnStmt{Return: stmt.Pos()})
	}
}

func hasNamedResult(results *ast.FieldList) bool {
	if results == nil {
		return false
	}
	for _, field := range results.List {
		for _, name := range field.Names {
			if name.Name != "_" {
				return true
			}
		}
	}
	return false
}

// recoveryAssignments selects the non-nil branch of a direct recover check.
// Only inline assignments, since a handler that re-panics must not return.
func (p *Preprocessor) recoveryAssignments(d *ast.DeferStmt) ([]ast.Node, bool) {
	lit, ok := ast.Unparen(d.Call.Fun).(*ast.FuncLit)
	if !ok || lit.Type.Params.NumFields() != 0 || len(lit.Body.List) != 1 {
		return nil, false
	}
	check, ok := lit.Body.List[0].(*ast.IfStmt)
	if !ok {
		return nil, false
	}
	cond, ok := ast.Unparen(check.Cond).(*ast.BinaryExpr)
	if !ok || cond.Op != token.NEQ {
		return nil, false
	}
	x, y := cond.X, cond.Y
	if p.pass.IsNil(x) {
		x, y = y, x
	}
	if !p.pass.IsNil(y) {
		return nil, false
	}

	var assignments []ast.Node
	if check.Init != nil {
		// In "if r := recover(); r != nil", the test must use that same r.
		init, ok := check.Init.(*ast.AssignStmt)
		if !ok || init.Tok != token.DEFINE || len(init.Lhs) != 1 || !p.isBuiltinCall(init.Rhs[0], "recover") {
			return nil, false
		}
		id, ok := ast.Unparen(x).(*ast.Ident)
		lhs, isIdent := init.Lhs[0].(*ast.Ident)
		if !ok || !isIdent || p.pass.TypesInfo.Uses[id] != p.pass.TypesInfo.Defs[lhs] {
			return nil, false
		}
		assignments = append(assignments, init)
	} else if !p.isBuiltinCall(x, "recover") {
		return nil, false
	}

	for _, stmt := range check.Body.List {
		if _, ok := stmt.(*ast.AssignStmt); !ok || p.callsNoReturn(stmt) {
			return nil, false
		}
		assignments = append(assignments, stmt)
	}
	return assignments, true
}

// callsNoReturn checks for a call that must execute and cannot return.
// The CFG builder only checks for termination in expression statements.
func (p *Preprocessor) callsNoReturn(node ast.Node) bool {
	cfgs := p.pass.ResultOf[ctrlflow.Analyzer].(*ctrlflow.CFGs)
	var found bool
	ast.Inspect(node, func(n ast.Node) bool {
		if found {
			return false
		}
		switch e := n.(type) {
		case *ast.FuncLit:
			return false // Creating a closure does not execute its body.
		case *ast.BinaryExpr:
			if e.Op == token.LAND || e.Op == token.LOR {
				// Only inspect the right operand if it must be evaluated.
				left := p.pass.TypesInfo.Types[e.X].Value
				if left == nil || constant.BoolVal(left) != (e.Op == token.LAND) {
					found = p.callsNoReturn(e.X)
					return false
				}
			}
		case *ast.CallExpr:
			// These builtins never evaluate their operands, even for variable-sized types.
			scope := types.Unsafe.Scope()
			switch typeutil.Callee(p.pass.TypesInfo, e) {
			case scope.Lookup("Sizeof"), scope.Lookup("Alignof"), scope.Lookup("Offsetof"):
				return false
			}
			if lit, ok := ast.Unparen(e.Fun).(*ast.FuncLit); ok {
				found = cfgs.FuncLit(lit).NoReturn()
			} else if fn := typeutil.StaticCallee(p.pass.TypesInfo, e); fn != nil {
				found = cfgs.NoReturn(fn)
			}
		}
		return !found
	})
	return found
}

func (p *Preprocessor) isBuiltinCall(expr ast.Expr, name string) bool {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	return ok && typeutil.Callee(p.pass.TypesInfo, call) == types.Universe.Lookup(name)
}
