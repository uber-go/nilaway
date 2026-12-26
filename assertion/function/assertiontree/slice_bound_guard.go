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

package assertiontree

import (
	"go/ast"
	"go/token"
	"go/types"

	"go.uber.org/nilaway/annotation"
	"go.uber.org/nilaway/util/analysishelper"
	"go.uber.org/nilaway/util/typeshelper"
)

// lengthBoundGuards recognizes conditions that bound an expression by the length or capacity of a
// slice, such as `n <= cap(s)` or `len(s) >= len(other)`, and returns functions that discharge, on
// the branch where the bound holds, the "sliced into" consumers of that slice whose indices are
// all zero when the slice is nil (see dischargeBoundedSliceAccesses). A nil slice has length and
// capacity zero, so a slicing index bounded by either is zero as well, and slicing a nil slice
// with zero indices does not panic. ok is false if the condition holds no such bound.
func lengthBoundGuards(pass *analysishelper.EnhancedPass, binExpr *ast.BinaryExpr) (trueCheck, falseCheck RootFunc, ok bool) {
	noop := func(*RootAssertionNode) {}
	trueCheck, falseCheck = noop, noop
	// addBound records that `bound <= len(slice)` (or cap) holds on the branch selected by
	// whenTrue.
	addBound := func(slice, bound ast.Expr, whenTrue bool) {
		discharge := func(node *RootAssertionNode) { node.dischargeBoundedSliceAccesses(slice, bound) }
		if whenTrue {
			trueCheck = composeRootFuncs(trueCheck, discharge)
		} else {
			falseCheck = composeRootFuncs(falseCheck, discharge)
		}
		ok = true
	}

	// `bound op len(slice)`: the bound holds when the condition is true for `<=`, `<` and `==`,
	// and when it is false for `>`, `>=` and `!=`.
	if slice, isBound := lenOrCapArg(pass, binExpr.Y); isBound {
		switch binExpr.Op {
		case token.LEQ, token.LSS, token.EQL:
			addBound(slice, binExpr.X, true)
		case token.GTR, token.GEQ, token.NEQ:
			addBound(slice, binExpr.X, false)
		}
	}
	// `len(slice) op bound`: the mirror image of the case above.
	if slice, isBound := lenOrCapArg(pass, binExpr.X); isBound {
		switch binExpr.Op {
		case token.GEQ, token.GTR, token.EQL:
			addBound(slice, binExpr.Y, true)
		case token.LSS, token.LEQ, token.NEQ:
			addBound(slice, binExpr.Y, false)
		}
	}

	return trueCheck, falseCheck, ok
}

// lenOrCapArg returns the argument `s` and true if expr is `len(s)` or `cap(s)`.
func lenOrCapArg(pass *analysishelper.EnhancedPass, expr ast.Expr) (ast.Expr, bool) {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return nil, false
	}
	fun, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return nil, false
	}
	switch pass.TypesInfo.ObjectOf(fun) {
	case typeshelper.BuiltinLen, typeshelper.BuiltinCap:
		return call.Args[0], true
	}
	return nil, false
}

// dischargeBoundedSliceAccesses removes the "sliced into" consumers of `slice` whose indices are
// each absent, zero, bounded by the length of the sliced expression (see isSafeSliceIndex), or
// equal to `bound`, given that `bound <= len(slice)` or `bound <= cap(slice)` holds here. Each such
// index is zero when the slice is nil, so the slicing cannot panic on a nil slice.
//
// Backpropagation carries a consumer from the slicing up to this check, so `bound` must have the
// same value at both points. It is therefore only accepted if it is built from constants and from
// variables of this function that are written nowhere except at their declaration (see
// isUnchangedBound). The sliced operand must be a variable or a field selection on one (see
// isPlainOperand).
//
// The result of the slicing keeps its nonnil producer (see ParseExprAsProducer), as it does
// under the existing heuristics that treat a slice compared with its length, as in `n <= len(s)`,
// as nonnil. Under the bound, the result is nil only when the slice is nil and every index is
// zero, i.e., when the result is empty.
func (r *RootAssertionNode) dischargeBoundedSliceAccesses(slice, bound ast.Expr) {
	if len(r.functionContext.slicedOperands) == 0 || !isPlainOperand(slice) {
		return
	}
	path := parseExpr(r, slice)
	if path == nil {
		return
	}
	node, _ := r.lookupPath(path)
	if node == nil || !r.isUnchangedBound(bound) {
		return
	}

	consumers := node.ConsumeTriggers()
	kept := make([]*annotation.ConsumeTrigger, 0, len(consumers))
	for _, consumer := range consumers {
		if _, isSliceAccess := consumer.Annotation.(*annotation.SliceAccess); isSliceAccess {
			if sliceExpr, ok := r.functionContext.slicedOperands[consumer.Expr]; ok &&
				r.isBoundedSliceIndex(sliceExpr.Low, sliceExpr.X, bound) &&
				r.isBoundedSliceIndex(sliceExpr.High, sliceExpr.X, bound) &&
				r.isBoundedSliceIndex(sliceExpr.Max, sliceExpr.X, bound) {
				continue
			}
		}
		kept = append(kept, consumer)
	}
	if len(kept) != len(consumers) {
		node.SetConsumeTriggers(kept)
	}
}

// isBoundedSliceIndex returns true if `index` is zero whenever `slice` is nil, given a bound that
// is known to be at most the length or capacity of that slice.
func (r *RootAssertionNode) isBoundedSliceIndex(index, slice, bound ast.Expr) bool {
	if r.isSafeSliceIndex(index, slice, true /* allowCap */) {
		return true
	}
	// Constants are compared by value: eqStable compares them by name, and an inner constant may
	// shadow the one the check used.
	indexValue, indexIsConst := r.Pass().ConstInt(index)
	boundValue, boundIsConst := r.Pass().ConstInt(bound)
	if indexIsConst || boundIsConst {
		return indexIsConst && boundIsConst && indexValue == boundValue
	}
	return r.eqStable(index, bound)
}

// isPlainOperand returns true if expr is a variable or a chain of field selections on one, such
// as `s` or `x.f.g`. Index expressions such as `ss[i]` are excluded: the index may change between
// the check and the slicing without any write to the slice itself.
func isPlainOperand(expr ast.Expr) bool {
	switch expr := ast.Unparen(expr).(type) {
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		return isPlainOperand(expr.X)
	default:
		return false
	}
}

// isUnchangedBound returns true if `bound` is a constant, a variable, or `len`/`cap` of a
// variable that is not a map or channel, where every variable is declared in this function (a
// parameter, the receiver, or a local outside any loop body) and is never written after its
// declaration, never has its address taken, and is never assigned in a nested function literal or
// a range clause.
func (r *RootAssertionNode) isUnchangedBound(bound ast.Expr) bool {
	if r.Pass().IsZero(bound) {
		return true
	}
	if _, isConst := r.Pass().ConstInt(bound); isConst {
		return true
	}
	if arg, ok := lenOrCapArg(r.Pass(), bound); ok {
		// The length of a map or channel changes on writes, sends and receives that do not
		// assign the variable, so only lengths that change with the variable itself qualify.
		if !typeshelper.HasStableLength(r.Pass().TypesInfo.TypeOf(arg)) {
			return false
		}
		bound = arg
	}
	ident, ok := ast.Unparen(bound).(*ast.Ident)
	if !ok {
		return false
	}
	variable, ok := r.ObjectOf(ident).(*types.Var)
	if !ok {
		return false
	}
	_, unchanged := r.functionContext.unchangedVars()[variable]
	return unchanged
}

// unchangedVarsCache stores the result of unchangedVars; vars is nil until it is computed.
type unchangedVarsCache struct {
	vars map[*types.Var]struct{}
}

// unchangedVars returns the variables declared in this function that are written only at their
// declaration, and whose declaration does not run again in a loop. It is computed on first use.
func (fc *FunctionContext) unchangedVars() map[*types.Var]struct{} {
	if fc.unchangedVarsCache.vars != nil {
		return fc.unchangedVarsCache.vars
	}

	var (
		fieldLists []*ast.FieldList
		body       *ast.BlockStmt
	)
	if fc.funcLit != nil {
		fieldLists = append(fieldLists, fc.funcLit.Type.Params)
		body = fc.funcLit.Body
	} else {
		fieldLists = append(fieldLists, fc.funcDecl.Recv, fc.funcDecl.Type.Params)
		body = fc.funcDecl.Body
	}
	info := fc.pass.TypesInfo

	// A backward goto can run a declaration again between a check and a later use, so the value
	// a variable had at the check may differ from the one at the use. Trust no variable then.
	if containsGoto(body) {
		fc.unchangedVarsCache.vars = make(map[*types.Var]struct{})
		return fc.unchangedVarsCache.vars
	}

	unchanged, unstable := classifyVars(body, info)
	for _, fieldList := range fieldLists {
		if fieldList == nil {
			continue
		}
		for _, field := range fieldList.List {
			for _, name := range field.Names {
				if variable, ok := info.Defs[name].(*types.Var); ok {
					unchanged[variable] = struct{}{}
				}
			}
		}
	}
	for variable := range unstable {
		delete(unchanged, variable)
	}

	// The next iteration of a loop runs the declarations in its body again, with the same effect.
	deleteLoopLocalVars(unchanged, body, info)

	// classifyVars only reports writes that backpropagation cannot see; drop every variable that
	// is written anywhere after its declaration as well.
	ast.Inspect(body, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.AssignStmt:
			// A `:=` that redeclares an existing variable writes it, and info.Uses holds such
			// identifiers while info.Defs holds the new ones.
			for _, lhs := range node.Lhs {
				deleteWrittenVar(unchanged, info, lhs)
			}
		case *ast.IncDecStmt:
			deleteWrittenVar(unchanged, info, node.X)
		}
		return true
	})

	fc.unchangedVarsCache.vars = unchanged
	return unchanged
}

// deleteLoopLocalVars removes from vars every variable declared inside the body of a for or range
// loop. Nested function literals are skipped: their variables are not visible to the enclosing
// body, and each literal is checked on its own when its body is analyzed.
func deleteLoopLocalVars(vars map[*types.Var]struct{}, body *ast.BlockStmt, info *types.Info) {
	var walk func(subtree ast.Node, insideLoop bool)
	walk = func(subtree ast.Node, insideLoop bool) {
		ast.Inspect(subtree, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.FuncLit:
				return false
			case *ast.ForStmt:
				if !insideLoop {
					walk(node.Body, true)
					return false
				}
			case *ast.RangeStmt:
				if !insideLoop {
					walk(node.Body, true)
					return false
				}
			case *ast.Ident:
				if variable, ok := info.Defs[node].(*types.Var); ok && insideLoop {
					delete(vars, variable)
				}
			}
			return true
		})
	}
	walk(body, false)
}

// deleteWrittenVar removes from vars the variable that expr writes, if expr is an identifier that
// refers to an existing variable.
func deleteWrittenVar(vars map[*types.Var]struct{}, info *types.Info, expr ast.Expr) {
	if ident, ok := ast.Unparen(expr).(*ast.Ident); ok {
		if variable, ok := info.Uses[ident].(*types.Var); ok {
			delete(vars, variable)
		}
	}
}

// containsGoto returns true if body contains a goto statement outside nested function literals.
// A goto cannot leave its function, so a jump inside a literal cannot rerun a declaration of the
// enclosing body; each literal is checked on its own when its body is analyzed.
func containsGoto(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		if _, isFuncLit := node.(*ast.FuncLit); isFuncLit {
			return false
		}
		if branch, ok := node.(*ast.BranchStmt); ok && branch.Tok == token.GOTO {
			found = true
		}
		return !found
	})
	return found
}
