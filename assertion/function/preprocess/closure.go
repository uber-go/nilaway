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
	if hasHiddenWrites(callee, closure, false, make(map[*ssa.Function]bool)) {
		return nil
	}
	return lit.Body
}

// The escape check protects the captured locations themselves. It can't
// tell whether a call changes a field or element read or assigned by the
// closure. In that case we also need to check the bodies of static helpers.
func needsHelperCheck(fn *ssa.Function) bool {
	for _, block := range fn.Blocks {
		for _, instr := range block.Instrs {
			switch instr := instr.(type) {
			case *ssa.UnOp:
				if _, capture := instr.X.(*ssa.FreeVar); !capture && !localStorage(instr.X) {
					return true // e.g. a field load after a call
				}
			case *ssa.Lookup, *ssa.Index, *ssa.Field:
				return true
			case *ssa.Store:
				if _, capture := instr.Addr.(*ssa.FreeVar); !capture {
					continue
				}
				// A fresh pointer to a scalar stays non-nil. A pointer
				// returned by a helper could instead come from a field
				// that an earlier call cleared.
				t := instr.Val.Type().Underlying()
				if ptr, ok := t.(*types.Pointer); ok && localStorage(instr.Val) {
					t = ptr.Elem().Underlying()
				}
				if basic, ok := t.(*types.Basic); !ok || basic.Kind() == types.UnsafePointer {
					return true
				}
			}
		}
	}
	return false
}

// Check nested closures for writes to captured variables. When there is also
// reachable storage to protect, follow static helpers and their callees too.
func hasHiddenWrites(fn *ssa.Function, outer *ssa.MakeClosure, checkPointees bool, checked map[*ssa.Function]bool) bool {
	if len(fn.Blocks) == 0 {
		return true // No body available to check.
	}
	nested := outer == nil
	hasCall := false
	for _, block := range fn.Blocks {
		for _, instr := range block.Instrs {
			switch instr := instr.(type) {
			case *ssa.Store:
				// Only the outer assignments are visible to backpropagation.
				// Nested stores must be confined to local storage.
				if nested && !localStorage(instr.Addr) {
					return true
				}
			case *ssa.MapUpdate:
				if nested {
					return true // The outer body can only initialize map literals.
				}
			case *ssa.Go, *ssa.Defer, *ssa.Send, *ssa.Select:
				return true
			case *ssa.Call:
				call := &instr.Call
				if builtin, ok := call.Value.(*ssa.Builtin); ok {
					switch builtin.Name() {
					case "clear", "copy", "delete", "close":
						return true
					case "append":
						if nested || !supportedAppend(instr) {
							return true
						}
					}
					continue
				}
				if !nested && !hasCall {
					checkPointees = needsHelperCheck(fn)
				}
				hasCall = true
				target := call.StaticCallee()
				if target == nil {
					return true
				}
				if (checkPointees || target.Parent() == fn) && !checked[target] {
					checked[target] = true
					if hasHiddenWrites(target, nil, checkPointees, checked) {
						return true
					}
				}
			}
		}
	}
	if outer == nil {
		return false
	}
	// Even without a call, an assignment can store a callback that later
	// changes a capture. Check both sides of the binding, since the callback
	// can be created in the caller or inside this closure.
	for i, binding := range outer.Bindings {
		if addressEscapes(binding, outer, false) || addressEscapes(fn.FreeVars[i], nil, false) {
			return true
		}
	}
	return false
}

// The ordinary assignment analysis models s = append(s, ...). Even this
// form can overwrite elements of another slice assigned in the same body,
// e.g. t = s[:0] followed by t = append(t, nil).
func supportedAppend(call *ssa.Call) bool {
	src, ok := call.Call.Args[0].(*ssa.UnOp)
	if !ok || src.Op != token.MUL || len(*call.Referrers()) != 1 {
		return false
	}
	store, ok := (*call.Referrers())[0].(*ssa.Store)
	if !ok || store.Addr != src.X {
		return false
	}
	for _, other := range call.Parent().FreeVars {
		if other == src.X {
			continue
		}
		for _, ref := range *other.Referrers() {
			if write, ok := ref.(*ssa.Store); ok && write.Addr == other {
				if _, scalar := write.Val.Type().Underlying().(*types.Basic); !scalar {
					return false
				}
			}
		}
	}
	return true
}

// A field or array element can belong to a local composite literal, or
// to an object reachable through a capture. Follow the address to its base.
func localStorage(addr ssa.Value) bool {
	switch addr := addr.(type) {
	case *ssa.Alloc:
		return true
	case *ssa.FieldAddr:
		return localStorage(addr.X)
	case *ssa.IndexAddr:
		return localStorage(addr.X)
	default:
		return false
	}
}

// addressEscapes follows a captured location into closures that bind it.
// A direct call can still return the address or a callback that writes to it.
// For an escaped callback, allow only loads, including through the captured
// pointer. A store through that pointer can invalidate a field or element.
func addressEscapes(addr ssa.Value, outer *ssa.MakeClosure, indirect bool) bool {
	for _, ref := range *addr.Referrers() {
		switch ref := ref.(type) {
		case *ssa.UnOp:
			if indirect && addressEscapes(ref, nil, true) {
				return true
			}
		case *ssa.Store:
			if indirect || ref.Addr != addr {
				return true
			}
		case *ssa.MakeClosure:
			if ref == outer {
				continue
			}
			fn := ref.Fn.(*ssa.Function)
			for i, binding := range ref.Bindings {
				if binding == addr && addressEscapes(fn.FreeVars[i], nil, indirect || !onlyCalledDirectly(ref)) {
					return true
				}
			}
		default:
			return true
		}
	}
	return false
}

func onlyCalledDirectly(closure *ssa.MakeClosure) bool {
	for _, ref := range *closure.Referrers() {
		// A direct defer doesn't expose the callback to another function.
		// closureCalls already excludes deferred writes to named results.
		if d, ok := ref.(*ssa.Defer); ok && d.Call.Value == closure {
			continue
		}
		if call, ok := ref.(*ssa.Call); !ok || call.Call.Value != closure {
			return false
		}
	}
	return true
}
