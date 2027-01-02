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
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"slices"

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
// Backpropagation carries a consumer from the slicing up to this check, so `bound` and `slice` must
// have the same value at both points. `bound` is therefore only accepted if it is built from
// constants and from variables of this function that are written nowhere except at their
// declaration (see isUnchangedBound), and `slice` only if it is a local variable that cannot be
// written behind backpropagation's back (see isTrackedOperand).
//
// Slicing a nil slice yields nil, so the consumers of the slicing's result, which were recorded on
// the slice by addSliceResultConsumers, take the place of each removed consumer: in
// `if n <= cap(s) { r := s[n:]; _ = r[0] }` the slicing is safe, but the index still needs a nonnil
// `s`.
func (r *RootAssertionNode) dischargeBoundedSliceAccesses(slice, bound ast.Expr) {
	if len(r.functionContext.slicedOperands) == 0 || !r.isTrackedOperand(slice) {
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
	changed := false
	for _, consumer := range consumers {
		access, isSliceAccess := consumer.Annotation.(*annotation.SliceAccess)
		if !isSliceAccess {
			kept = append(kept, consumer)
			continue
		}
		sliceExpr, ok := r.functionContext.slicedOperands[consumer.Expr]
		if !ok || !r.isBoundedSliceIndex(sliceExpr.Low, sliceExpr.X, bound) ||
			!r.isBoundedSliceIndex(sliceExpr.High, sliceExpr.X, bound) ||
			!r.isBoundedSliceIndex(sliceExpr.Max, sliceExpr.X, bound) {
			kept = append(kept, consumer)
			continue
		}
		changed = true
		if access.Result != nil {
			// The guards are those collected on the way from the slicing up to this check.
			kept = append(kept, &annotation.ConsumeTrigger{
				Annotation:           access.Result.Annotation.Copy(),
				Expr:                 access.Result.Expr,
				Guards:               consumer.Guards.Copy(),
				GuardMatched:         consumer.GuardMatched,
				IsSliceWrite:         access.Result.IsSliceWrite,
				ReassignedMapKeyVars: slices.Clone(access.Result.ReassignedMapKeyVars),
			})
		}
	}
	if changed {
		// Merging removes duplicates, e.g., if the slice itself already has the same consumer.
		node.SetConsumeTriggers(annotation.MergeConsumeTriggerSlices(kept, nil))
	}
}

// addSliceResultConsumers records on the operand of the slice expression `expr` that its result
// reaches `consumers`, in case a check discharges the "sliced into" consumer of that operand (see
// dischargeBoundedSliceAccesses). It does nothing if expr is not a slice expression that has such a
// consumer.
//
// Returned results are not recorded and stay nonnil. Functions such as `make(n int)` in math/big
// return `z[:n]` if n <= cap(z) and a new slice otherwise, so the result is nil only if the caller
// asked for zero elements, which cannot be told here. Recording them would report every caller that
// indexes the result.
func (r *RootAssertionNode) addSliceResultConsumers(expr ast.Expr, consumers []*annotation.ConsumeTrigger) {
	sliceExpr, ok := ast.Unparen(expr).(*ast.SliceExpr)
	if !ok || !typeshelper.IsDeeplyType[*types.Slice](r.Pass().TypesInfo.TypeOf(sliceExpr.X)) ||
		r.isSafeSlicing(sliceExpr) {
		return
	}
	for _, consumer := range consumers {
		// The result may itself be sliced again. Only its direct consumers are recorded, since
		// nesting them would never end for `s = s[n:]` in a loop.
		if isSliceResult(consumer) {
			continue
		}
		switch consumer.Annotation.(type) {
		case *annotation.UseAsReturn, *annotation.UseAsNonErrorRetDependentOnErrorRetNilability,
			*annotation.UseAsErrorRetWithNilabilityUnknown:
			continue
		}
		r.AddConsumption(&annotation.ConsumeTrigger{
			Annotation: &annotation.SliceAccess{
				ConsumeTriggerTautology: &annotation.ConsumeTriggerTautology{},
				Result:                  consumer,
			},
			Expr:                 sliceExpr.X,
			Guards:               consumer.Guards.Copy(),
			GuardMatched:         consumer.GuardMatched,
			ReassignedMapKeyVars: slices.Clone(consumer.ReassignedMapKeyVars),
		})
	}
}

// isSliceExpr returns true if expr is a slice expression.
func isSliceExpr(expr ast.Expr) bool {
	_, ok := ast.Unparen(expr).(*ast.SliceExpr)
	return ok
}

// isSliceResult returns true if consumer is a placeholder added by addSliceResultConsumers.
func isSliceResult(consumer *annotation.ConsumeTrigger) bool {
	access, ok := consumer.Annotation.(*annotation.SliceAccess)
	return ok && access.Result != nil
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

// isTrackedOperand returns true if expr is a variable declared in this function whose every write is
// visible to backpropagation. Unlike a bound, the variable may be reassigned, as in `s = s[:n]`:
// backpropagation moves its consumers to the assigned value, so they never reach a check of the old
// one. Fields and package-level variables are excluded because any call may write them, and index
// expressions such as `ss[i]` because the index may change.
func (r *RootAssertionNode) isTrackedOperand(expr ast.Expr) bool {
	ident, ok := ast.Unparen(expr).(*ast.Ident)
	if !ok {
		return false
	}
	variable, ok := r.ObjectOf(ident).(*types.Var)
	if !ok {
		return false
	}
	_, tracked := r.functionContext.localVars().tracked[variable]
	return tracked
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
	_, unchanged := r.functionContext.localVars().unchanged[variable]
	return unchanged
}

// constValue holds a compile-time constant value and the concrete type it carries.
type constValue struct {
	value constant.Value
	typ   types.Type
}

// localVars classifies the variables declared in a function by where they are written.
type localVars struct {
	// tracked holds the variables whose writes are all visible to backpropagation: their address
	// is never taken, and they are never assigned in a nested function literal or a range clause.
	tracked map[*types.Var]struct{}
	// unchanged holds the tracked variables that are written only at their declaration, and whose
	// declaration does not run again in a loop.
	unchanged map[*types.Var]struct{}
	// unchangedConsts maps each variable in unchanged whose single initializer is a compile-time
	// constant to that constant's value and type.
	unchangedConsts map[*types.Var]constValue
	// singleConstVars maps each tracked variable (outside goto functions) initialized to a
	// compile-time constant whose every other write assigns that same constant value (or itself)
	// to that constant's value and type.
	singleConstVars map[*types.Var]constValue
}

// localVars returns the classification of the variables declared in this function. It is computed
// on first use.
func (fc *FunctionContext) localVars() *localVars {
	if fc.localVarsCache.tracked != nil {
		return fc.localVarsCache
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

	tracked, unstable := classifyVars(body, info)
	for _, fieldList := range fieldLists {
		if fieldList == nil {
			continue
		}
		for _, field := range fieldList.List {
			for _, name := range field.Names {
				if variable, ok := info.Defs[name].(*types.Var); ok {
					tracked[variable] = struct{}{}
				}
			}
		}
	}
	for variable := range unstable {
		delete(tracked, variable)
	}
	fc.localVarsCache.tracked = tracked

	// A backward goto can run a declaration again between a check and a later use, so the value
	// a variable had at the check may differ from the one at the use. Trust no variable then.
	if containsGoto(body) {
		return fc.localVarsCache
	}

	// The next iteration of a loop runs the declarations in its body again, with the same effect.
	unchanged := maps.Clone(tracked)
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

	// Record compile-time constant initializers only for variables that remain unchanged.
	unchangedConsts := make(map[*types.Var]constValue)
	ast.Inspect(body, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.AssignStmt:
			if node.Tok == token.DEFINE && len(node.Lhs) == len(node.Rhs) {
				for i, lhs := range node.Lhs {
					recordConstInit(unchangedConsts, unchanged, info, lhs, node.Rhs[i])
				}
			}
		case *ast.ValueSpec:
			if len(node.Names) == len(node.Values) {
				for i, name := range node.Names {
					recordConstInit(unchangedConsts, unchanged, info, name, node.Values[i])
				}
			}
		}
		return true
	})

	fc.localVarsCache.unchanged = unchanged
	fc.localVarsCache.unchangedConsts = unchangedConsts
	fc.localVarsCache.singleConstVars = collectSingleConstVars(body, tracked, unchangedConsts, info)
	return fc.localVarsCache
}

// constValueForTarget returns the compile-time constant value and effective type of rhs when
// assigned to variable. It uses variable's concrete type when non-interface (e.g., `var k myKey = "a"`
// keeps myKey) and the defaulted RHS type for interface variables (e.g., `var k any = "a"` holds string).
func constValueForTarget(
	info *types.Info,
	variable *types.Var,
	rhs ast.Expr,
) (constValue, bool) {
	tv, ok := info.Types[rhs]
	if !ok || tv.Value == nil || tv.Value.Kind() == constant.Unknown || tv.Type == nil {
		return constValue{}, false
	}
	typ := variable.Type()
	if typ == nil || types.IsInterface(typ) {
		typ = types.Default(tv.Type)
	}
	return constValue{value: tv.Value, typ: typ}, true
}

// assignedConstValue returns the constant value and effective type of rhs when assigned to
// variable, including unchanged constant-initialized local variables.
func assignedConstValue(
	info *types.Info,
	unchangedConsts map[*types.Var]constValue,
	variable *types.Var,
	rhs ast.Expr,
) (constValue, bool) {
	if cv, ok := constValueForTarget(info, variable, rhs); ok {
		return cv, true
	}
	if ident, ok := ast.Unparen(rhs).(*ast.Ident); ok {
		if rhsVar, ok := info.ObjectOf(ident).(*types.Var); ok {
			cv, ok := unchangedConsts[rhsVar]
			return cv, ok
		}
	}
	return constValue{}, false
}

type constState struct {
	val     constValue
	hasVal  bool
	hasInit bool
	bad     bool
}

type singleConstCollector struct {
	states          map[*types.Var]*constState
	tracked         map[*types.Var]struct{}
	unchangedConsts map[*types.Var]constValue
	info            *types.Info
}

func (c *singleConstCollector) state(variable *types.Var) *constState {
	if _, ok := c.tracked[variable]; !ok {
		return nil
	}
	st := c.states[variable]
	if st == nil {
		st = &constState{}
		c.states[variable] = st
	}
	return st
}

func (c *singleConstCollector) disqualify(expr ast.Expr) {
	if ident, ok := ast.Unparen(expr).(*ast.Ident); ok {
		if variable, ok := c.info.ObjectOf(ident).(*types.Var); ok {
			if st := c.state(variable); st != nil {
				st.bad = true
			}
		}
	}
}

func (c *singleConstCollector) record(st *constState, cv constValue, isInit bool) {
	if isInit {
		st.hasInit = true
	}
	if !st.hasVal {
		st.val = cv
		st.hasVal = true
	} else if !equalConstValues(st.val, cv) {
		st.bad = true
	}
}

func (c *singleConstCollector) visit(node ast.Node) bool {
	switch node := node.(type) {
	case *ast.FuncLit:
		// Variables written inside closures are excluded from tracked by classifyVars; each
		// closure is analyzed on its own when its body is visited.
		return false
	case *ast.IncDecStmt:
		c.disqualify(node.X)
	case *ast.ValueSpec:
		for i, name := range node.Names {
			variable, ok := c.info.Defs[name].(*types.Var)
			if !ok {
				continue
			}
			st := c.state(variable)
			if st == nil {
				continue
			}
			if len(node.Names) != len(node.Values) {
				st.bad = true
				continue
			}
			cv, ok := constValueForTarget(c.info, variable, node.Values[i])
			if !ok {
				st.bad = true
				continue
			}
			c.record(st, cv, true)
		}
	case *ast.AssignStmt:
		if (node.Tok != token.DEFINE && node.Tok != token.ASSIGN) ||
			len(node.Lhs) != len(node.Rhs) {
			for _, lhs := range node.Lhs {
				c.disqualify(lhs)
			}
			return true
		}
		for i, lhs := range node.Lhs {
			ident, ok := ast.Unparen(lhs).(*ast.Ident)
			if !ok {
				continue
			}
			if variable, isDef := c.info.Defs[ident].(*types.Var); isDef {
				st := c.state(variable)
				if st == nil {
					continue
				}
				cv, ok := constValueForTarget(c.info, variable, node.Rhs[i])
				if !ok {
					st.bad = true
					continue
				}
				c.record(st, cv, true)
				continue
			}
			variable, isUse := c.info.Uses[ident].(*types.Var)
			if !isUse {
				continue
			}
			st := c.state(variable)
			if st == nil {
				continue
			}
			// Self-assignment preserves whatever value the variable holds.
			if rhsIdent, ok := ast.Unparen(node.Rhs[i]).(*ast.Ident); ok &&
				c.info.ObjectOf(rhsIdent) == variable {
				continue
			}
			cv, ok := assignedConstValue(c.info, c.unchangedConsts, variable, node.Rhs[i])
			if !ok {
				st.bad = true
				continue
			}
			c.record(st, cv, false)
		}
	}
	return true
}

// collectSingleConstVars finds every tracked variable in body that is initialized with a
// compile-time constant and whose every other write in body assigns the exact same constant value
// (or assigns the variable to itself).
func collectSingleConstVars(
	body *ast.BlockStmt,
	tracked map[*types.Var]struct{},
	unchangedConsts map[*types.Var]constValue,
	info *types.Info,
) map[*types.Var]constValue {
	c := singleConstCollector{
		states:          make(map[*types.Var]*constState),
		tracked:         tracked,
		unchangedConsts: unchangedConsts,
		info:            info,
	}
	ast.Inspect(body, c.visit)

	var out map[*types.Var]constValue
	for variable, st := range c.states {
		if st.hasInit && st.hasVal && !st.bad {
			if out == nil {
				out = make(map[*types.Var]constValue)
			}
			out[variable] = st.val
		}
	}
	return out
}

// recordConstInit stores the compile-time constant value and effective type of rhs for lhs if lhs
// declares a variable that remains in unchanged.
func recordConstInit(
	out map[*types.Var]constValue,
	unchanged map[*types.Var]struct{},
	info *types.Info,
	lhs, rhs ast.Expr,
) {
	ident, ok := ast.Unparen(lhs).(*ast.Ident)
	if !ok {
		return
	}
	// Use info.Defs so short redeclarations never attach a value to an existing variable.
	variable, ok := info.Defs[ident].(*types.Var)
	if !ok {
		return
	}
	if _, ok := unchanged[variable]; !ok {
		return
	}
	if cv, ok := constValueForTarget(info, variable, rhs); ok {
		out[variable] = cv
	}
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
