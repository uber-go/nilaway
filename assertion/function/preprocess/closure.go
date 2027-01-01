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
	// Store one reference to the validated body per call. Expanding the list of
	// statements here would multiply the CFG size by the number of assignments.
	for _, block := range graph.Blocks {
		for i, node := range block.Nodes {
			stmt, ok := node.(*ast.ExprStmt)
			if !ok {
				continue
			}
			call, ok := ast.Unparen(stmt.X).(*ast.CallExpr)
			if !ok {
				continue
			}
			if body := calls[call.Lparen]; body != nil {
				block.Nodes[i] = body
			}
		}
	}
}

// closureCalls resolves synchronous calls to local closures by call position.
// StaticCallee handles both direct calls and calls through a known function value.
// A go or defer instruction does not perform the writes at the call site.
func (p *Preprocessor) closureCalls(fn *ssa.Function) map[token.Pos]*ast.BlockStmt {
	calls := make(map[token.Pos]*ast.BlockStmt)
	// Validate each body once. Only the syntax is shared across calls, since
	// the values of the captured variables can change between them.
	bodies := make(map[*ssa.MakeClosure]*ast.BlockStmt)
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
				closure, ok := instr.Call.Value.(*ssa.MakeClosure)
				if callee == nil || callee.Parent() != fn || !ok {
					continue
				}
				body, ok := bodies[closure]
				if !ok {
					body = p.closureBody(callee, closure)
					bodies[closure] = body
				}
				if body != nil {
					calls[instr.Pos()] = body
				}
			}
		}
	}
	return calls
}

// closureBody accepts only straight-line assignments to captured variables.
// Parameters, results and closure-local declarations would need separate bindings
// for each invocation. Preserve the whole sequence or skip it entirely.
func (p *Preprocessor) closureBody(callee *ssa.Function, closure *ssa.MakeClosure) *ast.BlockStmt {
	lit, ok := callee.Syntax().(*ast.FuncLit)
	if !ok || lit.Type.Params.NumFields() != 0 || lit.Type.Results.NumFields() != 0 {
		return nil
	}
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
	}
	// A call on the right-hand side can undo an earlier assignment. Don't
	// inline just p = new(int) if a nested call could set p back to nil.
	if hasHiddenWrites(callee, closure) {
		return nil
	}
	return lit.Body
}

// hasHiddenWrites checks calls in the assignment body and at most one level
// of nested closures. Only the outer body's assignments are inlined. For
// a nested call, outer is nil and the enclosing bindings are checked by the caller.
func hasHiddenWrites(fn *ssa.Function, outer *ssa.MakeClosure) bool {
	nested := outer == nil
	hasCall := false
	for _, block := range fn.Blocks {
		for _, instr := range block.Instrs {
			switch instr := instr.(type) {
			case *ssa.Store:
				if !nested {
					continue
				}
				// A nested assignment can write a capture directly, through
				// a parameter, or through a pointer loaded from a variable.
				switch instr.Addr.(type) {
				case *ssa.FreeVar, *ssa.Parameter, *ssa.UnOp:
					return true
				}
			case ssa.CallInstruction:
				call := instr.Common()
				if _, builtin := call.Value.(*ssa.Builtin); builtin {
					continue
				}
				hasCall = true
				target := call.StaticCallee()
				if target == nil {
					return true
				}
				if target.Parent() == fn && (nested || hasHiddenWrites(target, nil)) {
					return true
				}
			}
		}
	}
	if !hasCall {
		return false
	}
	// The same captured location is a free variable in the body and a
	// binding in the caller. An alias or callback may have been created
	// on either side, even before the closure was defined.
	for i, v := range fn.FreeVars {
		if addressEscapes(v, nil) {
			return true
		}
		if outer != nil && addressEscapes(outer.Bindings[i], outer) {
			return true
		}
	}
	return false
}

// Loads and direct assignments don't pass the address on. Another closure
// can expose it to a helper unless all its uses are direct calls.
func addressEscapes(addr ssa.Value, outer *ssa.MakeClosure) bool {
	for _, ref := range *addr.Referrers() {
		switch ref := ref.(type) {
		case *ssa.UnOp:
			continue
		case *ssa.Store:
			if ref.Addr == addr {
				continue
			}
		case *ssa.MakeClosure:
			if ref == outer || onlyCalledDirectly(ref) {
				continue
			}
		}
		return true
	}
	return false
}

func onlyCalledDirectly(closure *ssa.MakeClosure) bool {
	for _, ref := range *closure.Referrers() {
		if call, ok := ref.(*ssa.Call); !ok || call.Call.Value != closure {
			return false
		}
	}
	return true
}
