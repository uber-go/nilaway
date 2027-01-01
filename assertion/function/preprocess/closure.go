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
	"go/token"
	"go/types"

	"golang.org/x/tools/go/analysis/passes/buildssa"
	"golang.org/x/tools/go/cfg"
	"golang.org/x/tools/go/ssa"
)

// inlineClosureAssignments exposes writes to captured variables to the caller's usual
// assignment analysis. The identifiers in the closure still refer to the same go/types
// objects, even when a variable is shadowed at the call site.
func (p *Preprocessor) inlineClosureAssignments(graph *cfg.CFG, decl *ast.FuncDecl) {
	obj, ok := p.pass.TypesInfo.Defs[decl.Name].(*types.Func)
	if !ok {
		return // Synthetic declaration for an anonymous function.
	}
	fn := p.pass.ResultOf[buildssa.Analyzer].(*buildssa.SSA).Pkg.Prog.FuncValue(obj)
	if fn == nil || len(fn.AnonFuncs) == 0 {
		return
	}
	calls := p.closureCalls(fn)
	if len(calls) == 0 {
		return
	}
	for _, block := range graph.Blocks {
		var nodes []ast.Node
		start := 0
		for i, node := range block.Nodes {
			stmt, ok := node.(*ast.ExprStmt)
			if !ok {
				continue
			}
			call, ok := ast.Unparen(stmt.X).(*ast.CallExpr)
			if !ok || calls[call.Lparen] == nil {
				continue
			}
			nodes = append(nodes, block.Nodes[start:i]...)
			nodes = append(nodes, calls[call.Lparen]...)
			start = i + 1
		}
		if start > 0 {
			block.Nodes = append(nodes, block.Nodes[start:]...)
		}
	}
}

// closureCalls resolves synchronous calls to local closures by call position.
// StaticCallee handles both direct calls and calls through a known function value.
// A go or defer instruction does not perform the writes at the call site.
func (p *Preprocessor) closureCalls(fn *ssa.Function) map[token.Pos][]ast.Node {
	calls := make(map[token.Pos][]ast.Node)
	for _, block := range fn.Blocks {
		for _, instr := range block.Instrs {
			switch instr := instr.(type) {
			case *ssa.Defer:
				// A defer can still overwrite a named result after it is assigned.
				// Leave these functions alone until we model deferred writes.
				if results := fn.Signature.Results(); results.Len() > 0 && results.At(0).Name() != "" {
					return nil
				}
			case *ssa.Call:
				callee := instr.Call.StaticCallee()
				if callee == nil || callee.Parent() != fn || len(callee.FreeVars) == 0 {
					continue
				}
				lit, ok := callee.Syntax().(*ast.FuncLit)
				if !ok {
					continue
				}
				if writes := p.closureAssignments(lit); len(writes) > 0 {
					calls[instr.Pos()] = writes
				}
			}
		}
	}
	return calls
}

// closureAssignments accepts only straight-line assignments to captured variables.
// Parameters, results and closure-local declarations would need separate bindings
// for each invocation. Preserve the whole sequence or skip it entirely.
func (p *Preprocessor) closureAssignments(lit *ast.FuncLit) []ast.Node {
	if lit.Type.Params.NumFields() != 0 || lit.Type.Results.NumFields() != 0 {
		return nil
	}
	var writes []ast.Node
	for _, stmt := range lit.Body.List {
		assign, ok := stmt.(*ast.AssignStmt)
		if !ok || assign.Tok != token.ASSIGN {
			return nil
		}
		// Tuple assignments can introduce error or ok guards keyed by AST identity.
		// Reusing those nodes at multiple call sites would conflate distinct guards.
		if len(assign.Lhs) != len(assign.Rhs) {
			return nil
		}
		for _, lhs := range assign.Lhs {
			id, ok := ast.Unparen(lhs).(*ast.Ident)
			if !ok {
				return nil
			}
			v, ok := p.pass.TypesInfo.Uses[id].(*types.Var)
			if !ok || v.Kind() == types.PackageVar {
				return nil
			}
		}
		writes = append(writes, assign)
	}
	return writes
}
