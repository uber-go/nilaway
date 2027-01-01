//  Copyright (c) 2023 Uber Technologies, Inc.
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
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"

	"go.uber.org/nilaway/annotation"
	"go.uber.org/nilaway/config"
	"go.uber.org/nilaway/guard"
	"go.uber.org/nilaway/util/analysishelper"
	"go.uber.org/nilaway/util/asthelper"
	"go.uber.org/nilaway/util/typeshelper"
)

// RootAssertionNode is the object that will be directly handled by the propagation algorithm,
// their only children should be VarAssertionNodes and FuncAssertionNodes
//
// the triggers field keeps track of productions and consumptions that have been directly matched
// its consumeTriggers field should be kept empty
//
// //nilable(funcObj)
type RootAssertionNode struct {
	assertionNodeCommon
	triggers []annotation.FullTrigger

	// funcObj does not have to be set. When set, it indicates the object corresponding to this function
	funcObj *types.Func

	// exprNonceMap maps expressions to nonces created to track their contracts
	exprNonceMap guard.ExprNonceMap

	// functionContext holds the context of the function during backpropagation. The state includes
	// map objects that are created at initialization, and configurations that are passed through function analyzer.
	functionContext FunctionContext
}

// LocationOf returns the location of the given expression.
func (r *RootAssertionNode) LocationOf(expr ast.Expr) token.Position {
	return r.Pass().PosToLocation(expr.Pos())
}

// CallSiteLocationOf returns the location that identifies the given call in call-site annotation
// sites. It is the position of the left parenthesis of the call, since the calls in a chain such
// as `x.f().g().f()` all start at the same position (that of `x`).
func (r *RootAssertionNode) CallSiteLocationOf(call *ast.CallExpr) token.Position {
	return r.Pass().PosToLocation(call.Lparen)
}

// HasContract returns if the given function has any contracts.
func (r *RootAssertionNode) HasContract(funcObj *types.Func) bool {
	_, ok := r.functionContext.funcContracts[funcObj]
	return ok
}

// hasCallSiteContract returns if the given call to funcObj applies the contracts of funcObj, i.e.,
// whether the call uses call-site annotation sites for the contract input and the results.
func (r *RootAssertionNode) hasCallSiteContract(funcObj *types.Func, call *ast.CallExpr) bool {
	if !r.HasContract(funcObj) {
		return false
	}
	if funcObj.Signature().Params().Len() > 0 {
		return true
	}
	_, _, ok := r.contractRecvAtCall(call)
	return ok
}

// ContractRecvExpr returns the expression passed as the receiver in the given call to funcObj, a
// method without declared parameters whose contract is therefore about its receiver (see
// functioncontracts.contractParam). For example, it returns `x` for `x.foo()` (including an
// addressable value `x` that is implicitly passed as `&x`) and for `(*T).foo(x)`. It returns false
// if funcObj is not such a method, or if the receiver is not a single expression at the call site,
// e.g., for a method promoted from an embedded field, where the receiver is the embedded field
// rather than `x`.
func ContractRecvExpr(info *types.Info, call *ast.CallExpr, funcObj *types.Func) (ast.Expr, bool) {
	sig := funcObj.Signature()
	if sig.Recv() == nil || sig.Params().Len() != 0 {
		return nil, false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil, false
	}
	selection, ok := info.Selections[sel]
	if !ok || len(selection.Index()) != 1 {
		return nil, false
	}
	_, ptrRecv := sig.Recv().Type().Underlying().(*types.Pointer)
	switch selection.Kind() {
	case types.MethodVal:
		// A pointer calling a value method is dereferenced before the call. The receiver is then
		// `*sel.X`, which has no expression of its own, so leave the call to the selector path,
		// which checks that dereference.
		if selection.Indirect() && !ptrRecv {
			return nil, false
		}
		return sel.X, true
	case types.MethodExpr:
		// Likewise, `(*T).m(p)` for a value method m passes `*p` as the receiver, not `p`.
		if _, ptrExpr := selection.Recv().Underlying().(*types.Pointer); ptrExpr && !ptrRecv {
			return nil, false
		}
		if len(call.Args) == 1 {
			return call.Args[0], true
		}
	}
	return nil, false
}

// recvIsImplicitAddr returns whether the given call `x.m()` to the method m passes the implicit
// address `&x` of an addressable value `x` as the receiver, i.e., whether m has a pointer receiver
// and `x` is not a pointer. Such a receiver is never nil, even if `x` is a nil value (e.g., of a
// slice or map type).
func recvIsImplicitAddr(info *types.Info, call *ast.CallExpr, funcObj *types.Func) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && selectsViaImplicitAddr(info, sel, funcObj)
}

// selectsViaImplicitAddr is [recvIsImplicitAddr] for the selector `x.m` itself, which also covers
// method values that are not called in place.
func selectsViaImplicitAddr(info *types.Info, sel *ast.SelectorExpr, funcObj *types.Func) bool {
	selection, ok := info.Selections[sel]
	if !ok || selection.Kind() != types.MethodVal {
		return false
	}
	recv := funcObj.Signature().Recv()
	if recv == nil {
		return false
	}
	_, ptrRecv := recv.Type().Underlying().(*types.Pointer)
	_, ptrExpr := selection.Recv().Underlying().(*types.Pointer)
	return ptrRecv && !ptrExpr
}

// contractRecvAtCall returns the receiver expression and the called method, and true, if the given
// call applies the contracts of a method whose contract is about its receiver.
func (r *RootAssertionNode) contractRecvAtCall(call *ast.CallExpr) (ast.Expr, *types.Func, bool) {
	ident := asthelper.FuncIdentFromCallExpr(call)
	if ident == nil {
		return nil, nil, false
	}
	funcObj, ok := r.ObjectOf(ident).(*types.Func)
	if !ok {
		return nil, nil, false
	}
	// Use the same rule as findCallsToContractedFunctions, which decides the calls that the flow
	// from the receiver to the result is duplicated to. For any other contract, the call keeps the
	// shared receiver and return sites.
	if !r.functionContext.funcContracts.HasOnlyNonNilToNonNil(funcObj) {
		return nil, nil, false
	}
	// The flow from the receiver to the result of a method is duplicated to its call sites only
	// for methods analyzed in this package (see duplicateFullTriggersFromContractedFunctionsToCallers),
	// so a method imported from another package keeps its shared receiver and return sites.
	if funcObj.Pkg() != r.Pass().Pkg {
		return nil, nil, false
	}
	recv, ok := ContractRecvExpr(r.Pass().TypesInfo, call, funcObj)
	if !ok {
		return nil, nil, false
	}
	return recv, funcObj, true
}

// MinimalString for a RootAssertionNode returns a minimal string representation of that root node
func (r *RootAssertionNode) MinimalString() string {
	return fmt.Sprintf("root<func: %s>", r.functionContext.funcDecl.Name)
}

// AddNewTriggers adds the given new triggers to the existing set of triggers of this node
func (r *RootAssertionNode) AddNewTriggers(newTrigger ...annotation.FullTrigger) {
	// Placeholders for the result of a slicing are not consumers of their own.
	newTrigger = slices.DeleteFunc(slices.Clone(newTrigger), func(trigger annotation.FullTrigger) bool {
		return isSliceResult(trigger.Consumer)
	})
	r.triggers = annotation.MergeFullTriggers(r.triggers, newTrigger...)
}

// FuncDecl returns the underlying function declaration of this node
func (r *RootAssertionNode) FuncDecl() *ast.FuncDecl {
	return r.functionContext.funcDecl
}

// Pass the overarching analysis pass
func (r *RootAssertionNode) Pass() *analysishelper.EnhancedPass {
	return r.functionContext.pass
}

// FuncNameIdent returns the function name identifier node
func (r *RootAssertionNode) FuncNameIdent() *ast.Ident {
	return r.functionContext.funcDecl.Name
}

// DefaultTrigger is not well defined for root nodes
func (r *RootAssertionNode) DefaultTrigger() annotation.ProducingAnnotationTrigger {
	panic("DefaultTrigger() not defined for RootAssertionNodes")
}

// BuildExpr is not well defined for root nodes
func (r *RootAssertionNode) BuildExpr(_ ast.Expr) ast.Expr {
	panic("BuildExpr() not defined for RootAssertionNodes")
}

// Root for a RootAssertionNode is the identity function
func (r *RootAssertionNode) Root() *RootAssertionNode {
	return r
}

// Size for a RootAssertionNode also includes the full triggers
func (r *RootAssertionNode) Size() int {
	size := 1 + len(r.ConsumeTriggers()) + len(r.triggers)
	for _, child := range r.Children() {
		size += child.Size()
	}
	return size
}

// FuncObj returns the underlying function declaration of this node as a types.Func
func (r *RootAssertionNode) FuncObj() *types.Func {
	if r.funcObj == nil {
		r.funcObj = r.ObjectOf(r.FuncNameIdent()).(*types.Func)
	}
	return r.funcObj
}

// GetNonce returns the nonce associated with the passed expression, if one exists. the boolean
// return indicates whether a nonce was found
func (r *RootAssertionNode) GetNonce(expr ast.Expr) (guard.Nonce, bool) {
	guard, ok := r.exprNonceMap[expr]
	return guard, ok
}

// GetTriggers returns the full triggers accumulated at this root node
func (r *RootAssertionNode) GetTriggers() []annotation.FullTrigger {
	return r.triggers
}

// GetDeclaringIdent finds the identifier that serves as the declaration of the passed object
func (r *RootAssertionNode) GetDeclaringIdent(obj types.Object) *ast.Ident {
	if ident, ok := r.functionContext.declaringIdentCache[obj]; ok {
		return ident
	}

	ident := r.computeDeclaringIdent(obj)
	r.functionContext.declaringIdentCache[obj] = ident
	return ident
}

func (r *RootAssertionNode) computeDeclaringIdent(obj types.Object) *ast.Ident {
	if path, ok := GetDeclaringPath(r.Pass(), obj.Pos(), obj.Pos()); ok && len(path) > 0 {
		// The identifier at the position of the object does not always denote it. The implicit
		// variable of a type switch case clause is positioned at the symbolic variable in the
		// switch header, e.g., `n` in `switch n := v.(type)`, which has no object of its own (see
		// types.Info.Implicits). In that case we fall back to a fake identifier below.
		if ident, ok := path[0].(*ast.Ident); ok && ident.Name == obj.Name() && r.Pass().TypesInfo.ObjectOf(ident) != nil {
			return ident
		}
		// In case the declaration is package.ident
		if sel, ok := path[1].(*ast.SelectorExpr); ok {
			if sel.Sel.Name == obj.Name() {
				return sel.Sel
			}
		}
	}

	// create a fake object just to allow lookups
	fakeIdent := &ast.Ident{
		NamePos: obj.Pos(),
		Name:    obj.Name(),
		Obj:     nil,
	}

	r.functionContext.AddFakeIdent(fakeIdent, obj)
	return fakeIdent
}

// ObjectOf is the same as [types.Info.ObjectOf], but if an identifier cannot be looked up (e.g.,
// it is an artificial identifier we created to aid the analysis), we look up the internal backup
// map instead. ObjectOf returns nil if and only if both attempts fail.
func (r *RootAssertionNode) ObjectOf(ident *ast.Ident) types.Object {
	obj := r.Pass().TypesInfo.ObjectOf(ident)
	if obj != nil {
		return obj
	}
	// check if ident points to an anonymous function literal
	if funcLit := getFuncLitFromAssignment(ident); funcLit != nil {
		if info, ok := r.functionContext.funcLitMap[funcLit]; ok {
			return info.FakeFuncObj
		}
	}
	return r.functionContext.findFakeIdent(ident)
}

// funcArgsFromCallExpr returns the set of arguments that are passed to the method at the call site. If the method
// is an anonymous function, it expands the argument set with the closure variables collected for that function
func (r *RootAssertionNode) funcArgsFromCallExpr(expr *ast.CallExpr) []ast.Expr {
	fun := expr.Fun

	if ident, ok := fun.(*ast.Ident); ok {
		// if the declaration of the ident points to a function literal node,
		// then update fun with the function literal node
		if funcLit := getFuncLitFromAssignment(ident); funcLit != nil {
			fun = funcLit
		}
	}

	switch fun := fun.(type) {
	case *ast.SelectorExpr:
		if r.isType(fun.X) {
			return expr.Args[1:]
		}
	case *ast.FuncLit:
		if info, ok := r.functionContext.funcLitMap[fun]; ok {
			// The closure variables are passed at the position of their fake parameters (see
			// anonymousfunc.createFakeFuncDecl): after the regular arguments, so before the
			// variadic arguments if the function literal is variadic.
			pos := len(expr.Args)
			if sig := r.Pass().TypesInfo.TypeOf(fun).(*types.Signature); sig.Variadic() {
				pos = min(pos, sig.Params().Len()-1)
			}
			args := make([]ast.Expr, 0, len(expr.Args)+len(info.ClosureVars))
			args = append(args, expr.Args[:pos]...)
			for _, closure := range info.ClosureVars {
				args = append(args, closure.Ident)
			}
			return append(args, expr.Args[pos:]...)
		}
	}

	return expr.Args
}

// Equal returns true iff a is the same path as b
// nilable(a, b)
func (r *RootAssertionNode) Equal(a, b TrackableExpr) bool {
	return len(a) == len(b) && r.IsPrefix(a, b)
}

// IsPrefix returns true iff a is a prefix of b
func (r *RootAssertionNode) IsPrefix(a, b TrackableExpr) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if len(b) < len(a) {
		return false
	}
	for i := range a {
		if !r.shallowEqNodes(a[i], b[i]) {
			return false
		}
	}
	return true
}

// IsStrictPrefix returns true iff a is a prefix of b and a does not equal b
func (r *RootAssertionNode) IsStrictPrefix(a, b TrackableExpr) bool {
	return len(b) > len(a) && r.IsPrefix(a, b)
}

func newRootAssertionNode(exprNonceMap guard.ExprNonceMap, functionContext FunctionContext) *RootAssertionNode {
	return &RootAssertionNode{
		exprNonceMap:    exprNonceMap,
		functionContext: functionContext,
	}
}

// linkPath builds a new assertion tree from the given path and attaches the consumers
// to its last node. The caller can still add children before merging the tree into r.
func (r *RootAssertionNode) linkPath(path TrackableExpr, consumers []*annotation.ConsumeTrigger) *RootAssertionNode {
	root := newRootAssertionNode(make(guard.ExprNonceMap), r.functionContext)
	var currNode AssertionNode = root // use this currNode to build a linear tree to merge into r
	for _, node := range path {
		currNode.SetChildren([]AssertionNode{node})
		node.SetParent(currNode)
		currNode = node
	}
	currNode.SetConsumeTriggers(consumers)
	// Resolve only this call's consumers before merging with other calls to the same
	// method. Keep the path for explicit nil checks and accesses to result fields.
	if f, ok := currNode.(*funcAssertionNode); ok && f.call != nil && r.functionContext.guardedReceiverCalls[f.call.Lparen] {
		root.matchConsumeTriggers(f, &annotation.ProduceTrigger{
			Annotation: &annotation.ProduceTriggerNever{},
			Expr:       f.call,
		})
	}
	return root
}

// AddConsumption takes the knowledge that consumer.expr will be consumed at a site characterized by the trigger
// consumer.annotation, and incorporate it into the assertion tree self
func (r *RootAssertionNode) AddConsumption(consumer *annotation.ConsumeTrigger) {

	// we check if the type of the expression `expr` prevents it from ever being nil in the first place
	if r.Pass().ExprBarsNilness(consumer.Expr) {
		return // expr cannot be nil, so do nothing
	}

	path, producers := r.ParseExprAsProducer(consumer.Expr, false)
	if path == nil { // expr is not trackable
		if producers == nil {
			// Here we can infer that the expression is non-nil by definition. Instead of ignoring creation of a trigger,
			// particularly for always safe tracking, we create a trigger with ProduceTriggerNever.
			if c, ok := consumer.Annotation.(*annotation.UseAsReturn); ok && c.IsTrackingAlwaysSafe {
				r.AddNewTriggers(annotation.FullTrigger{
					Producer: &annotation.ProduceTrigger{
						Annotation: &annotation.ProduceTriggerNever{},
						Expr:       consumer.Expr,
					},
					Consumer: consumer,
				})
			}
			r.addSliceResultConsumers(consumer.Expr, []*annotation.ConsumeTrigger{consumer})
			return
		}
		if len(producers) != 1 {
			panic("multiply-returning function call was passed to AddConsumption")
		}
		// expr can be nil - complete the trigger and add to root
		r.AddNewTriggers(annotation.FullTrigger{
			// we are consuming the expression directly - so only its shallow nilability counts
			Producer: producers[0].GetShallow(),
			Consumer: consumer,
		})
	} else {
		// we're adding a fresh node to the assertion tree to represent this consumption!
		newRoot := r.linkPath(path, []*annotation.ConsumeTrigger{consumer})
		// merge it in - increasing the set of consumeTrigges as far as the path already exists
		// in the assertion tree and extending the tree beyond that
		// TODO - possibly avoid merging in a whole new path
		// ^^^^ But I suspect gains would be marginal or non-existant - same logic either way
		r.mergeInto(r, newRoot)
	}
}

// This function takes an expression, represented as a path of AssertionNodes returned from ParseExprAsProducer,
// and searches for it in the assertion tree self
//
// if nodePtr != nil, it was found, and whichChild indicates which child it is of its parent.
// if nodePtr == nil, the expression was not trackable, or it was trackable but not present
//
// nilable(path, nodePtr)
func (r *RootAssertionNode) lookupPath(path TrackableExpr) (nodePtr AssertionNode, whichChild int) {
	if path == nil {
		// expr is not trackable - return nil
		return nil, 0
	}
	// lookup that path in r
	nodePtr = r    // this tracks our lookup
	whichChild = 0 // this tracks which child number we took to reach that lookup - useful for removing
lookup:
	for _, node := range path {
		for i, child := range nodePtr.Children() {
			if r.shallowEqNodes(node, child) {
				nodePtr = child
				whichChild = i
				continue lookup
			}
		}
		// path does not exist in r, so even though the expr is trackable no assertions we're tracking care about it
		return nil, 0
	}
	return nodePtr, whichChild

}

// AddProduction takes the knowledge that producer.expr will have a value produced by the trigger producer.annotation,
// and incorporates it into the assertion tree rootNode
func (r *RootAssertionNode) AddProduction(producer *annotation.ProduceTrigger, deeperProducer ...*annotation.ProduceTrigger) {
	path, _ := r.ParseExprAsProducer(producer.Expr, false)
	currNode, whichChild := r.lookupPath(path)
	if currNode == nil {
		return // we don't care if this expression has a value produced because it's not tracked
	}
	// If we've reached here, that means currNode points to a subtree of r matching producer.expr
	// since a value has now been produced for producer.expr, we can remove it from the assertion tree.
	// Note that it's safe to remove the entire subtree under current node, since productions to paths accessible
	// from the current expression and happening before the current line will have no effect on those paths'
	// values going forward.
	// e.g. in `x.f = nonNilVal(); x = foo(); x.f.g()` the production at `x = foo()` also has the effect of
	// invalidating the previous assignment to `x.f`.

	r.triggerProductions(currNode, producer, deeperProducer...)

	detachFromParent(currNode, whichChild)
}

// triggerProductions takes a node (assumed to be attached to its parent) and matches any of its
// consumeTriggers with the given produceTrigger, as well as matching any more deeply found consumeTriggers
// with the default non-tracked produceTriggers of their consuming expressions. Direct children of the
// node being produced also have the option to be matches with a single optionally passed `deeperProducer`,
// used for assignments by values with known deep nilness properties.
func (r *RootAssertionNode) triggerProductions(node AssertionNode, producer *annotation.ProduceTrigger, deeperProducer ...*annotation.ProduceTrigger) {

	// first we check if we were passed a deeper producer. If so, we use it to produce any \
	// indexAssertionNode children of the currNode
	if len(deeperProducer) != 0 {
		if len(deeperProducer) != 1 {
			// TODO: consider allowing multiple levels of deeper producers to be passed -
			//   but very incompatible with current annotations approach so not yet
			panic("for now - only one level of deeper producer is supported, don't pass more")
		}
		for _, child := range node.Children() {
			if child, ok := child.(*indexAssertionNode); ok {
				r.triggerProductions(child, deeperProducer[0])
			}
		}
	}
	// for any consumeTriggers as the indexed expr, directly match them with this produceTrigger
	r.matchConsumeTriggers(node, producer)

	// 	now we search for any deeper consumeTriggers in our indexed subtree, trying to match them
	// with default producers as we go. These default producers are constructed using the methods
	// BuildExpr and DefaultTrigger of assertion nodes. The former allows us to build up an expression
	// to use to symbolize the production, and the latter allows us to point out the particular
	// annotation that will yield the production of the found consumeTrigger

	var processChildren func(ast.Expr, AssertionNode)
	processChildren = func(producingSubexpr ast.Expr, node AssertionNode) {
		for _, child := range node.Children() {
			producingExpr := child.BuildExpr(producingSubexpr)

			r.matchConsumeTriggers(child, &annotation.ProduceTrigger{
				Annotation: child.DefaultTrigger(),
				Expr:       producingExpr,
			})
			processChildren(producingExpr, child)
		}
	}

	processChildren(producer.Expr, node)
}

// matchConsumeTriggers matches the consumeTriggers of the given node with the given produceTrigger
// and removes them from the node.
func (r *RootAssertionNode) matchConsumeTriggers(node AssertionNode, producer *annotation.ProduceTrigger) {
	for _, consumer := range node.ConsumeTriggers() {
		r.AddNewTriggers(annotation.FullTrigger{
			Producer: producer,
			Consumer: consumer,
		})
	}

	node.SetConsumeTriggers(nil)
}

// GuardMatchBehavior as a type represents the set of possible effects of obtaining a guard match.
type GuardMatchBehavior = int

const (
	// ContinueTracking is a GuardMatchBehavior indicating that the field
	// GuardMatched should be set to true and the ConsumeTrigger that was matched should
	// otherwise be left in the assertion tree to flow through the function
	ContinueTracking GuardMatchBehavior = iota

	// ProduceAsNonnil is a GuardMatchBehavior indicating that the ConsumeTrigger
	// that was matched should be treated as nonnil-produced at this point, using the
	// trigger OkReadReflCheck
	ProduceAsNonnil
)

// AddGuardMatch takes an expression, and sees if that expression is mapped to a nonce
// indicating a RichCheckEffect that has been propagated from the concrete site of a check to the
// earlier site whose nilability semantics depend on that check.
// If it is mapped to a nonce, it sees if that expression is also present in the assertion
// tree with a consume trigger guarded by that nonce. This indicates that the flow we were
// looking for - for example, from `v` in `v, ok := m[k]` to `if ok {needsNonnil(v)}` - exists.
// The function takes a `GuardMatchBehavior` indicating what to do if the guard is found,
// for now, either continue tracking its expression or produce it as nonnil.
//
// To elaborate further, here is a complete rundown of the guarding mechanism.
//
// During preprocessing (preprocess_blocks.go) some statements are identified as producing a `RichCheckEffect`
// - a contract indicating that certain conditionals later in the program should have an effect on the
// semantics of that earlier statement. As an example, if `v, ok := m[k]` is encountered, then regardless
// of the deep nilability of `m`, `v` will be nilable. However, if `ok` is checked later in the program,
// it will be exactly as nilable as `m` is deeply nilable. This non-local reliance is propagated in the
// form of a RichCheckEffect that takes a GuardNonce uniquely generated corresponding to the AST node `v`
// at that site, and indicates that any time the expression `ok` is checked to be true, `v` should have
// that GuardNonce added to the set `Guards` of all of its `ConsumeTrigger`s. This indicates that those
// consumptions occur in a context "guarded" by that check. These `Guards` sets are intersected at control
// flow points (see `MergeConsumeTriggerSlices`), to ensure that the presence of a guard on a consumer
// really does indicate that it only occurs in a context in which the appropriate check has been made.
//
// This intersecting guard propagation then ensures that by the time any `ConsumeTrigger`s reach the
// statement that was dependent on the associated nonce, they will contain the information of whether
// they are properly guarded by that nonce. For example, in the below code snippet, line 1 will
// associate a nonce with `v`, to be applied when `ok` is checked. That contract will be propagated
// to the check on line 3 by a RichCheckEffect, so when backpropagation occurs across that positive branch
// of the check, it will see that `v` has two ConsumeTriggers, one generated by line 4 and one generated
// by line 7, and apply the nonce guard to both. However, on unifying the two branches, it will see that
// the ConsumeTrigger generated on line 7 is present on both sides, so it will intersect the Guards sets
// on each side and erase the nonce. Two ConsumeTriggers will then reach line 1, one from line 4 and
// one from line 7, but only the one from line 4 will have the appropriate nonce in its Guards set.
//
// ```
//
//	1 v, ok := m[k]
//	2
//	3 if ok {
//	4    consume(v)
//	5 }
//	6
//	7 consume(v)
//
// ```
//
// The role of this function, AddGuardMatch, is to look at an expression, take all the ConsumeTriggers
// for that expression in the current assertion tree, and set GuardMatched to true for them if they
// have the appropriate nonce in their Guards set. In the above example, this function would be called
// when backpropagating across line 1 with `v` for expr. The appropriate nonce would be found, and this
// function would see that it is present for 4's ConsumeTrigger but not 7's. Thus 4's would get
// GuardMatched set to true and 7's would not. If both of these ConsumeTriggers flowed to the beginning
// of the program, then they would get matched with a default ProduceTrigger as a deep read of `m`, which
// `checkGuardOnFullTrigger` would invalidate unless paired with a ConsumeTrigger with GuardMatched = true.
// GuardMatched for a ConsumeTrigger takes a conjunction over all paths from that production site to
// that ConsumeTrigger, so it is true iff the trigger has had every guard in its Guards set required
// every time it has passed through a contract-generating statement on any path.
//
// This description characterizes the `ContinueTracking` behavior. A simpler alternative, `ProduceAsNonnil`,
// indicates that if the appropriate nonce is found in a ConsumeTrigger's Guards set, the ConsumeTrigger
// should be matched immediately with a ProduceTrigger indicating nonnil production. This behavior is
// appropriate, for example, for the map itself in a read `v, ok := m[k]` - where consumptions of `m`
// guarded by a check `ok == true` are guaranteed to be produced as nonnil
func (r *RootAssertionNode) AddGuardMatch(expr ast.Expr, behavior GuardMatchBehavior) {
	guard, ok := r.GetNonce(expr)

	if !ok {
		return
	}

	exprPath, _ := r.ParseExprAsProducer(expr, false)
	currNode, _ := r.lookupPath(exprPath)
	if currNode == nil {
		return // we don't care if this expression could become guarded because it's not tracked
	}
	consumers := currNode.ConsumeTriggers()
	switch behavior {
	case ContinueTracking:
		for i, consumer := range consumers {
			if consumer.Guards.Contains(guard) && !consumer.GuardMatched {
				consumers[i].GuardMatched = true
			}
		}
		// Match field guards before result production detaches the consumers.
		if r.functionContext.functionConfig.EnableStructInitV2 {
			matchGuardFieldSubtree(currNode, guard)
		}
	case ProduceAsNonnil:
		var newConsumers []*annotation.ConsumeTrigger
		for _, consumer := range consumers {
			if consumer.Guards.Contains(guard) {
				r.AddNewTriggers(annotation.FullTrigger{
					Producer: &annotation.ProduceTrigger{
						Annotation: &annotation.OkReadReflCheck{ProduceTriggerNever: &annotation.ProduceTriggerNever{}},
						Expr:       expr,
					},
					Consumer: consumer,
				},
				)
			} else {
				newConsumers = append(newConsumers, consumer)
			}
		}
		consumers = newConsumers
	}

	currNode.SetConsumeTriggers(consumers)
}

// consumeIndexExpr adds a consumer for `expr` being indexed, where isWrite indicates whether the
// indexed element is assigned to (`expr[i] = x`) instead of read. A write is only marked as one if
// `expr` is a variable or a field, e.g., `s` or `t.s`. Other paths are too often another slice by the
// time of the write: the element `s[i]` may be replaced, also for a literal `i`, and `append(t, s)[0]`
// has the path of `s[0]`.
func (r *RootAssertionNode) consumeIndexExpr(expr ast.Expr, isWrite bool) {
	t := r.Pass().TypesInfo.Types[expr].Type
	switch {
	case typeshelper.IsDeeplyType[*types.Slice](t):
		r.AddConsumption(&annotation.ConsumeTrigger{
			Annotation:   &annotation.SliceAccess{ConsumeTriggerTautology: &annotation.ConsumeTriggerTautology{}},
			Expr:         expr,
			Guards:       guard.NoGuards(),
			IsSliceWrite: isWrite && asthelper.IsFieldSelectorChain(ast.Unparen(expr)),
		})
	case typeshelper.IsDeeplyType[*types.Pointer](t):
		// The only pointer type that can be indexed is a pointer to an array, which implicitly
		// dereferences the pointer: p[i] is shorthand for (*p)[i].
		r.AddConsumption(&annotation.ConsumeTrigger{
			Annotation: &annotation.PtrLoad{ConsumeTriggerTautology: &annotation.ConsumeTriggerTautology{}},
			Expr:       expr,
			Guards:     guard.NoGuards(),
		})
	}
}

// addAssignedComputation is AddComputation for an expression that is assigned to.
func (r *RootAssertionNode) addAssignedComputation(expr ast.Expr) {
	if index, ok := ast.Unparen(expr).(*ast.IndexExpr); ok {
		r.consumeIndexExpr(index.X, true)
		r.AddComputation(index.X)
		r.AddComputation(index.Index)
		return
	}
	r.AddComputation(expr)
}

// removeSliceWrites removes the consumers for writes to an index of the slice at the given path. It
// must only be called where the slice is known to be nonnil. Writes before pos are kept: they are only
// reached in the next iteration of a loop, so the first iteration may still write to a nil slice.
func (r *RootAssertionNode) removeSliceWrites(path TrackableExpr, pos token.Pos) {
	node, _ := r.lookupPath(path)
	if node == nil {
		return
	}
	node.SetConsumeTriggers(slices.DeleteFunc(node.ConsumeTriggers(), func(c *annotation.ConsumeTrigger) bool {
		return c.IsSliceWrite && c.Expr.Pos() >= pos
	}))
}

// unmarkSliceWrites makes the consumers for index writes in the given subtree normal ones, such that
// removeSliceWrites keeps them. It is for subtrees that move to a path that may be a different slice.
func unmarkSliceWrites(node AssertionNode) {
	for _, consumer := range node.ConsumeTriggers() {
		consumer.IsSliceWrite = false
	}
	for _, child := range node.Children() {
		unmarkSliceWrites(child)
	}
}

// AddComputation takes the knowledge that the expression expr has to be computed to generate any necessary assertions to
// ensure that the access is safe. This will take the form of nested calls to AddConsumption
//
// basic semantics: any ast node with an ast.Expr field recurs into that field
func (r *RootAssertionNode) AddComputation(expr ast.Expr) {
	switch expr := expr.(type) {
	// We seek to recur through the AST to look for any sites at which an expression
	// must be non-nil we ignore any expressions that provide types not values since
	// assignments and branching can't happen within expressions in Go, the order in
	// which we recur doesn't matter
	case *ast.BinaryExpr:
		// Process the binary expression `X op Y` in reverse, i.e., add consumers for Y first and then X
		r.AddComputation(expr.Y)

		// Consider the example of the binary expression in: `x != nil && x.f != nil && x.f.g == 1`.
		// If the binary expr is a short-circuiting `&&`, recursively iterate through every sub-expression in a
		// right-to-left manner to check if any of the previous expressions contain appropriate negative nil checks that
		// can mark the subsequent dereference of that expression as safe. For example, `x.f != nil` can mark the field
		// access `x.f.g` as safe. Similarly, `x != nil` makes `x.f` safe. The expressions are marked safe by adding a
		// producer right away to match with a consumer for that expression.
		//
		// An AST binary expression has two parts: X and Y. We recursively iterate through Y first and then X to achieve
		// the right-to-left processing described above. We use `AddNilCheck()` to check if the expression is an
		// atomic nil check or len check, i.e., not compounded with other expressions, and get the function pointer for
		// the appropriate action to be taken. For `x != nil`, `AddNilCheck()` returns a function pointer for adding a
		// nil check producer for the true branch, while a noop for the false branch, and vice versa for `x == nil`.
		// In this case, with a `&&` short-circuiting operator, we only need to care about the true branch since the Y
		// expression won't be executed if the X expression is false.
		//
		// Considering the above example,
		// round 1: expr.Y: x.f.g == 1, and expr.X: x != nil && x.f != nil =>  AddNilCheck() returns noop since Y is not a nil check and X is non-atomic.
		// round 2: expr.Y: x.f != nil, and expr.X: x != nil => AddNilCheck() returns successfully for both X and Y, where Y marks x.f.g as safe and X marks x.f as safe
		//
		// A similar approach is followed for the `||` operator, where we only need to care about the false branch since the
		// Y expression won't be executed if the X expression is true.
		switch expr.Op {
		case token.LAND:
			for _, e := range [...]ast.Expr{expr.Y, expr.X} {
				if trueNilCheck, _, isNoop := AddNilCheck(r.Pass(), e); !isNoop {
					trueNilCheck(r)
				}
			}
		case token.LOR:
			for _, e := range [...]ast.Expr{expr.Y, expr.X} {
				if _, falseNilCheck, isNoop := AddNilCheck(r.Pass(), e); !isNoop {
					falseNilCheck(r)
				}
			}
		}

		r.AddComputation(expr.X)
	case *ast.CallExpr:
		// Compile-time constants such as unsafe.Sizeof(*p) and len(*arrayPtr) do not actually
		// evaluate their operands. It is a compile-time constant computed by the type checker. So,
		// here we can skip if we encounter such constant.
		if r.Pass().TypesInfo.Types[expr].Value != nil {
			return
		}
		if recv, recvFunc, ok := r.contractRecvAtCall(expr); ok {
			// This is a call to a method whose contract is about its receiver. Similar to the
			// arguments of a function with contracts, the receiver is consumed at a new receiver
			// site at every call site.
			//
			// An addressable value `x` calling a pointer method is implicitly passed as `&x`,
			// which is never nil, even if `x` itself is a nil slice or map. So `x` must not flow
			// into the receiver site, which is then left unconstrained, as for an argument that
			// is never nil.
			if !recvIsImplicitAddr(r.Pass().TypesInfo, expr, recvFunc) {
				r.AddConsumption(&annotation.ConsumeTrigger{
					Annotation: &annotation.RecvPass{
						TriggerIfNonNil: &annotation.TriggerIfNonNil{
							Ann: &annotation.CallSiteRecvAnnotationKey{
								FuncDecl: recvFunc,
								Location: r.CallSiteLocationOf(expr),
							},
						}},
					Expr:   recv,
					Guards: guard.NoGuards(),
				})
			}
			r.AddComputation(recv)
		} else {
			r.AddComputation(expr.Fun)
		}
		exprArgs := r.funcArgsFromCallExpr(expr)
		var consumeArg func(int, ast.Expr)
		consumeArgNoop := func(int, ast.Expr) {}
		consumeArgTrigger := func(fdecl *types.Func) func(int, ast.Expr) {
			// this returns a function that adds a consume trigger for the i-th argument to
			// an annotated function call. One case we handle specially is that of a
			// multiply-returning function passed directly to a multiple param function, say
			// `foo(bar())`. In that case, we eagerly generate full triggers matching the
			// producer for the i-th result of `bar()` to a consumer for the i-th parameter
			// of `foo()`. In that case, since adding the consumer is already handled by the
			// call to `consumeArgTrigger` itself, the returned `func(i, expr)` becomes a
			// no-op. In all other cases, the function returned by `consumeArgTrigger` will
			// add a consumption on the annotation of the i-th parameter of `fdecl` and the
			// expression `expr` to the root node.
			if len(exprArgs) == 1 {
				if argFunc, ok := exprArgs[0].(*ast.CallExpr); ok {
					handleArgFuncIdent := func(argFuncIdent *ast.Ident) bool {
						if r.isFunc(argFuncIdent) {
							funcObj := r.ObjectOf(argFuncIdent).(*types.Func)

							// Check if it is a rich check effect function call. If yes, the error (or ok) result is
							// passed along with the other results, so the guarding responsibility transfers to the
							// receiving function, exactly as when the results are returned directly (see the
							// GuardMatched handling for direct returns in backprop.go). We therefore generate the
							// triggers with a guard-matched consumer instead of suppressing them, keeping the
							// nilability flow intact without flagging the pass itself (issue #101).
							isRichCheck := typeshelper.FuncIsErrReturning(funcObj.Signature()) || typeshelper.FuncIsOkReturning(funcObj.Signature())
							if n := typeshelper.FuncNumResults(funcObj); n > 1 {
								// is a pass of a multiply returning function to another function
								_, producers := r.ParseExprAsProducer(argFunc, true)
								if len(producers) != n {
									// Skip the call if we cannot pair each producer with its parameter.
									return true
								}
								for i, producer := range producers {
									r.AddNewTriggers(annotation.FullTrigger{
										// the argument is consumed directly - it's deep nilability
										// doesn't matter (but it would if we were checking correct
										// variance of nilability types)
										Producer: producer.GetShallow(),
										Consumer: &annotation.ConsumeTrigger{
											Annotation: &annotation.ArgPass{
												TriggerIfNonNil: &annotation.TriggerIfNonNil{
													Ann: annotation.ParamKeyFromArgNum(fdecl, i),
												}},
											Expr:         argFunc,
											Guards:       guard.NoGuards(),
											GuardMatched: isRichCheck,
										},
									})
								}
								// we have already handled
								return true
							}
							// is a pass of a function to another function, but not multiply returning
							return false
						}
						// in this case - the identifier for the argument function did not have
						// a declaration available, so don't try to consume it
						return true
					}
					switch argFunc := argFunc.Fun.(type) {
					case *ast.Ident:
						if handleArgFuncIdent(argFunc) {
							return consumeArgNoop
						}
					case *ast.SelectorExpr:
						if handleArgFuncIdent(argFunc.Sel) {
							return consumeArgNoop
						}
					default:
						// application is anonymous - no annotations
						// TODO implement
						// unfortunately, we can't compute the appropriate consumption here
						return consumeArgNoop
					}
				}
			}
			return func(i int, arg ast.Expr) {
				// Compare the argument itself rather than its index, since the closure variables
				// passed to a variadic function literal come before the variadic arguments.
				if expr.Ellipsis != token.NoPos && arg == expr.Args[len(expr.Args)-1] {
					// this is an unpacking of a variadic argument: i.e. the call `foo(_, _, a...)`
					r.AddNewTriggers(annotation.FullTrigger{
						Producer: &annotation.ProduceTrigger{
							Annotation: exprAsDeepProducer(r, arg),
							Expr:       arg,
						},
						Consumer: &annotation.ConsumeTrigger{
							Annotation: &annotation.ArgPass{
								TriggerIfNonNil: &annotation.TriggerIfNonNil{
									Ann: annotation.ParamKeyFromArgNum(fdecl, i),
								}},
							Expr:   arg,
							Guards: guard.NoGuards(),
						},
					})
				} else {
					var paramKey annotation.Key
					if r.HasContract(fdecl) {
						// Creates a new param site with location information at every call site
						// for a function with contracts. The param site is unique at every call
						// site, even with the same function called.
						paramKey = annotation.NewCallSiteParamKey(fdecl, i, r.LocationOf(arg))
					} else {
						paramKey = annotation.ParamKeyFromArgNum(fdecl, i)
					}
					consumer := annotation.ConsumeTrigger{
						Annotation: &annotation.ArgPass{
							TriggerIfNonNil: &annotation.TriggerIfNonNil{
								Ann: paramKey,
							}},
						Expr:   arg,
						Guards: guard.NoGuards(),
					}
					r.AddConsumption(&consumer)

					// If arg is a deep type, we add a full trigger for it to track its deep nilability.
					// ```
					// E.g., func bar(s []*int) {
					//   foo(s) // <-- track shallow and deep nilability of `s` here
					// }
					// ```
					if typeshelper.IsDeep(r.Pass().TypesInfo.TypeOf(arg)) {
						deepProducer := &annotation.ProduceTrigger{
							Annotation: exprAsDeepProducer(r, arg),
							Expr:       arg,
						}
						deepConsumer := &annotation.ConsumeTrigger{
							Annotation: &annotation.ArgPassDeep{
								TriggerIfDeepNonNil: &annotation.TriggerIfDeepNonNil{
									Ann: paramKey,
								}},
							Expr:   arg,
							Guards: guard.NoGuards(),
						}
						// since this is an implicit tracking of the deep nilability of arg, we don't need to
						// check for its guarding
						deepConsumer.Annotation.SetNeedsGuard(false)

						r.AddNewTriggers(annotation.FullTrigger{
							Producer: deepProducer,
							Consumer: deepConsumer,
						})
					}
				}
			}
		}

		callee := getFuncIdent(expr, &r.functionContext)
		if callee != nil && !r.isFunc(callee) {
			// A call through a function value that is statically known to hold a declared function
			// (e.g. `var ProcessFunc = process` followed by `ProcessFunc(x)`) is analyzed as a call
			// to that function, so its arguments are consumed against its parameter annotations.
			if variable, ok := r.ObjectOf(callee).(*types.Var); ok {
				if target, ok := r.funcValueTargets()[variable]; ok {
					callee = target
				}
			}
		}

		if callee != nil && r.isFunc(callee) {
			// here we have found a call to a function whose declaration we have access to,
			// so we can mark its arguments as consumed
			consumeArg = consumeArgTrigger(r.ObjectOf(callee).(*types.Func))

			if r.functionContext.functionConfig.EnableStructInitCheck {
				// Add Productions for struct field params
				r.addProductionForFuncCallArgAndReceiverFields(expr, callee)

				// Add Consumptions for struct field params
				r.addConsumptionsForArgAndReceiverFields(expr, callee)
			}

		} else {
			// here we have found either a builtin function like make or new,
			// or a typecast like int(x) - in either case (at least for now), do nothing to try
			// to consume the arguments
			consumeArg = consumeArgNoop
		}

		if r.functionContext.functionConfig.EnableStructInitV2 {
			if target, ok := typeshelper.ResolveStaticCallTarget(r.Pass().TypesInfo, expr); ok {
				// Bind shallow result sources before param-out so they observe post-call values.
				r.bindShallowCallResultArgs(expr, target.Origin)
				r.addCallParamOutFieldProducers(expr, target)
				r.bindForwardedParamOut(expr, target)
				r.bindArgAndReceiverFieldsToContext(expr, target)
			}
		}

		// when we reach this point, consumeArg will be set to a no-op exactly if we don't know
		// how to process consumption of this function's arguments (e.g. anonymous funcs) or if
		// we already have, namely through the multiple consumption case above

		for i, arg := range exprArgs {
			consumeArg(i, arg) // if arguments are to a known-annotated function, consume with its annotations
			r.AddComputation(arg)
		}
	case *ast.CompositeLit:
		for _, elt := range expr.Elts {
			r.AddComputation(elt)
		}
	case *ast.IndexExpr:
		r.consumeIndexExpr(expr.X, false)
		r.AddComputation(expr.X)
		r.AddComputation(expr.Index)
	case *ast.KeyValueExpr:
		r.AddComputation(expr.Key)
		r.AddComputation(expr.Value)
	case *ast.ParenExpr:
		r.AddComputation(expr.X)
	case *ast.SelectorExpr:
		// check if this is just qualifying a package:
		if id, ok := expr.X.(*ast.Ident); ok {
			if r.isPkgName(id) {
				return
			}
		}

		// A selector expression (`X.Sel`, where X is an expression and Sel is a selector) can be handled in the following two ways:
		// - (1) Allow the expression X to be nilable by creating a TriggerIfNonNil consumer for it. This is a special case,
		//       with so far the only known case being of method invocations for supporting nilable receivers. Our support
		//       is currently limited to enabling this analysis only if the below criteria is satisfied.
		//       - Check 1: selector expression is a method invocation (e.g., `s.foo()`)
		//       - Check 2: receiver is a pointer receiver (e.g., `func (s *S) foo()` or `func (*S) foo()`). Go automatically
		//			dereferences a value (non-pointer) receiver when a method is called on a pointer to the type. This means that
		//			this is not a candidate for analyzing nilable receiver, instead we should check for nilablilty of the
		//			receiver at the call site itself.
		//       - In-scope flow:
		//       	- Check 3: the invoked method is in scope
		//       	- Check 4: the invoking expression (caller) is of a non-interface type (e.g., struct or named). (We are
		//       		restricting support only for non-interfaces due to the challenges of secret nil for interfaces.)
		//       - Out-of-scope flow:
		//          - Check 5: consider the criteria satisfied to support optimistic default
		//
		// - (2) Don't allow the expression X to be nilable by creating a FldAccess (ConsumeTriggerTautology) consumer for it.
		//       This is default behavior which gets triggered if the above special case is not satisfied.

		allowNilable := false
		if funcObj, ok := r.ObjectOf(expr.Sel).(*types.Func); ok { // Check 1:  selector expression is a method invocation
			recv := funcObj.Type().(*types.Signature).Recv()
			if typeshelper.IsPointer(recv.Type()) { // Check 2: receiver is an explicit or implicit pointer receiver
				conf := r.Pass().ResultOf[config.Analyzer].(*config.Config)
				if conf.IsPkgInScope(funcObj.Pkg()) { // Check 3: invoked method is in scope
					// Here, `t` can only be of type interface, struct, or named, of which we only support for struct and named types.
					if !typeshelper.IsDeeplyType[*types.Interface](r.Pass().TypesInfo.TypeOf(expr.X)) { // Check 4: invoking expression (caller) is of a non-interface type (e.g., struct or named)
						allowNilable = true
						// We are in the special case of supporting nilable receivers! Can be nilable depending on declaration annotation/inferred nilability.
						// If Go passes `&x` implicitly, the receiver is never nil, even if `x` is a
						// nil slice or map, so `x` must not flow into the receiver site.
						if !selectsViaImplicitAddr(r.Pass().TypesInfo, expr, funcObj) {
							r.AddConsumption(&annotation.ConsumeTrigger{
								Annotation: &annotation.RecvPass{
									TriggerIfNonNil: &annotation.TriggerIfNonNil{
										Ann: &annotation.RecvAnnotationKey{
											FuncDecl: funcObj,
										},
									}},
								Expr:   expr.X,
								Guards: guard.NoGuards(),
							})
						}
					}
				} else { // Check 5: invoked method is out of scope
					// We are setting an optimistic default here for methods out of scope, specifically to avoid
					// false positives being reported for methods in generated code. It means that such external
					// methods are assumed to be safely handling nil receivers
					allowNilable = true
				}
			}
		}
		if !allowNilable {
			// We are in the default case -- it's a field/method access! Must be non-nil.
			r.AddConsumption(&annotation.ConsumeTrigger{
				Annotation: &annotation.FldAccess{ConsumeTriggerTautology: &annotation.ConsumeTriggerTautology{}, Sel: r.ObjectOf(expr.Sel)},
				Expr:       expr.X,
				Guards:     guard.NoGuards(),
			})
		}

		r.AddComputation(expr.X)
	case *ast.SliceExpr:
		// similar to index case

		if typeshelper.IsDeeplyType[*types.Pointer](r.Pass().TypesInfo.TypeOf(expr.X)) {
			// Slicing a pointer to an array implicitly dereferences the pointer (p[low:high] is
			// shorthand for (*p)[low:high]), so the pointer must be non-nil regardless of the
			// indices -- even for forms like p[:0] that are safe on a nil slice.
			r.AddConsumption(&annotation.ConsumeTrigger{
				Annotation: &annotation.PtrLoad{ConsumeTriggerTautology: &annotation.ConsumeTriggerTautology{}},
				Expr:       expr.X,
				Guards:     guard.NoGuards(),
			})
		} else if !r.isSafeSlicing(expr) {
			// safe slicing contains b[:0] b[0:0] b[0:] b[:] b[:0:0] b[0:0:0] and length-bounded
			// forms such as b[:len(b)], which are safe even when b is nil, so we do not create
			// consumer triggers for those slicing. For all the other slicing, the slice must be
			// nonnil, so we create a consumer trigger. A later check such as `n <= cap(b)` may
			// still discharge it (see dischargeBoundedSliceAccesses).
			r.functionContext.slicedOperands[expr.X] = expr
			r.AddConsumption(&annotation.ConsumeTrigger{
				Annotation: &annotation.SliceAccess{ConsumeTriggerTautology: &annotation.ConsumeTriggerTautology{}},
				Expr:       expr.X,
				Guards:     guard.NoGuards(),
			})
		}

		r.AddComputation(expr.X)
		r.AddComputation(expr.Low)
		r.AddComputation(expr.High)
		r.AddComputation(expr.Max)
	case *ast.StarExpr:
		// pointer load! definitely must be non-nil
		r.AddConsumption(&annotation.ConsumeTrigger{
			Annotation: &annotation.PtrLoad{ConsumeTriggerTautology: &annotation.ConsumeTriggerTautology{}},
			Expr:       expr.X,
			Guards:     guard.NoGuards(),
		})
		r.AddComputation(expr.X)
	case *ast.TypeAssertExpr:
		// doesn't need to be non-nil, but really should be
		r.AddComputation(expr.X)
	case *ast.UnaryExpr:
		// Note if expr.Op == token.ARROW it represents a channel receive (<-X), and we have:
		// (1) A receive from a nil channel blocks forever;
		// (2) A receive from a closed channel returns the zero value immediately.
		// (1) falls out of scope of NilAway, and we have a lot of valid Go code that receives
		// from nil channels (e.g., select statements with nilable channels). So we do not create
		// consumer for the channel variable here. For (2), since we currently do not track the
		// state of channels, we currently cannot support it either.
		// TODO: rethink our strategy of handling channels (#192).
		r.AddComputation(expr.X)
	case *ast.FuncLit:
		// TODO: analyze the bodies of anonymous functions
	default:
		// TODO - once debugger is working - fill in cases here
		// if we don't recognize the node - do nothing
	}
}

// getFuncIdent returns the function identified from a call expression. If the function
// is an anonymous function, it will return the fake function declaration created in the
// function analyzer
func getFuncIdent(expr *ast.CallExpr, fc *FunctionContext) *ast.Ident {
	// Resolve calls with explicit type arguments, e.g. f[T]() or f[T, U]().
	// The type checker distinguishes f[T]() from an indexed call like handlers[i]().
	switch expr.Fun.(type) {
	case *ast.IndexExpr, *ast.IndexListExpr:
		target, ok := typeshelper.ResolveStaticCallTarget(fc.pass.TypesInfo, expr)
		if !ok || !canReuseGenericAnalysis(target) {
			return nil
		}
	}
	ident := asthelper.FuncIdentFromCallExpr(expr)

	var funcLit *ast.FuncLit
	// if ident is nil, check if the expr represents a FuncLit node
	if ident == nil {
		funcLit, _ = expr.Fun.(*ast.FuncLit)
	} else {
		// check if the declaration the ident points to a function literal node
		funcLit = getFuncLitFromAssignment(ident)
	}

	if funcLit != nil {
		if info, ok := fc.funcLitMap[funcLit]; ok {
			return info.FakeFuncDecl.Name
		}
	}

	return ident
}

// canReuseGenericAnalysis reports whether the declaration's parameter and result
// annotations apply unchanged to this call.
//
// We can reuse the analysis of func freshPair[A, B any]() (*int, *string)
// because the result types are fixed.
//
// We cannot reuse the analysis of func zeroPair[A, B any]() (a A, b B) { return }.
// The first result is 0 in zeroPair[int, string]() and nil in zeroPair[*int, string]().
func canReuseGenericAnalysis(target typeshelper.StaticCallTarget) bool {
	decl, inst := target.Origin.Signature(), target.Signature
	return decl.Recv() == nil &&
		types.Identical(decl.Params(), inst.Params()) &&
		types.Identical(decl.Results(), inst.Results())
}

// getFuncLitFromAssignment if the declaration of the ident is an assignment
// statement and Rhs of the assignment is a call expression which represents an
// anonymous function, returns the ident of the fake function declaration created
// for that. Otherwise, return nil.
func getFuncLitFromAssignment(ident *ast.Ident) *ast.FuncLit {
	if ident == nil || ident.Obj == nil || ident.Obj.Decl == nil {
		return nil
	}

	if assign, ok := ident.Obj.Decl.(*ast.AssignStmt); ok {
		// TODO get the correct ident for many to one assignments
		if len(assign.Lhs) != len(assign.Rhs) {
			return nil
		}

		for i := range assign.Lhs {
			if assign.Lhs[i].(*ast.Ident).Obj != ident.Obj {
				continue
			}
			if rhs, ok := assign.Rhs[i].(*ast.FuncLit); ok {
				return rhs
			}
		}
	}

	return nil
}

// funcValueDeclaration records a function value variable and the identifier its declaration
// initializes it with.
type funcValueDeclaration struct {
	variable *types.Var
	target   *ast.Ident
}

// isStaticFuncValueTarget reports whether the declaration initializes the variable with a declared
// function that is not a method, and whether the variable cannot be assigned anywhere else. An
// exported package-level variable can be assigned by an importing package, so its initializer is
// not the only value it can hold.
func isStaticFuncValueTarget(info *types.Info, variable *types.Var, target *ast.Ident) bool {
	if pkg := variable.Pkg(); pkg != nil && variable.Parent() == pkg.Scope() && variable.Exported() {
		return false
	}
	function, ok := info.Uses[target].(*types.Func)
	return ok && function.Signature().Recv() == nil
}

// funcValueTargets returns the function value variables of the package that are statically known to
// hold a declared function, mapped to the identifier of that function. A variable qualifies when its
// declaration initializes it directly with a declared function (e.g. `var ProcessFunc = process`, or
// `f := process`), the function is not a method (so the call signature matches its parameters), and
// the variable is never reassigned or address-taken anywhere in the package, so the initializer is
// the only value it can hold.
func (r *RootAssertionNode) funcValueTargets() map[*types.Var]*ast.Ident {
	if targets := r.functionContext.funcValueTargets; targets != nil {
		return targets
	}

	// The walk below runs in closures, so it only appends to slices: appending to a nil slice is
	// safe, while writing to a captured map from a closure is a nil map write as far as the
	// analysis of the closure itself can tell.
	var declarations []funcValueDeclaration
	var reassignments []*types.Var

	info := r.Pass().TypesInfo
	record := func(variable *types.Var, value ast.Expr) {
		if ident, ok := ast.Unparen(value).(*ast.Ident); ok {
			declarations = append(declarations, funcValueDeclaration{variable: variable, target: ident})
		}
	}

	for _, file := range r.Pass().Files {
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.AssignStmt:
				for i, lhs := range node.Lhs {
					ident, ok := ast.Unparen(lhs).(*ast.Ident)
					if !ok {
						continue
					}
					if node.Tok == token.DEFINE {
						if variable, ok := info.Defs[ident].(*types.Var); ok && len(node.Lhs) == len(node.Rhs) {
							record(variable, node.Rhs[i])
						} else if variable, ok := info.Uses[ident].(*types.Var); ok {
							// a short variable declaration may reuse a variable that already exists, which
							// assigns to it rather than declaring a new one
							reassignments = append(reassignments, variable)
						}
						continue
					}
					if variable, ok := info.Uses[ident].(*types.Var); ok {
						reassignments = append(reassignments, variable)
					}
				}
			case *ast.RangeStmt:
				// `for _, f = range ...` assigns to the variables in the key and value positions
				if node.Tok == token.ASSIGN {
					for _, expr := range [...]ast.Expr{node.Key, node.Value} {
						if expr == nil {
							continue
						}
						if ident, ok := ast.Unparen(expr).(*ast.Ident); ok {
							if variable, ok := info.Uses[ident].(*types.Var); ok {
								reassignments = append(reassignments, variable)
							}
						}
					}
				}
			case *ast.ValueSpec:
				if len(node.Names) != len(node.Values) {
					break
				}
				for i, name := range node.Names {
					if variable, ok := info.Defs[name].(*types.Var); ok {
						record(variable, node.Values[i])
					}
				}
			case *ast.UnaryExpr:
				// a variable whose address is taken can be assigned through the pointer
				if node.Op == token.AND {
					if ident, ok := ast.Unparen(node.X).(*ast.Ident); ok {
						if variable, ok := info.Uses[ident].(*types.Var); ok {
							reassignments = append(reassignments, variable)
						}
					}
				}
			}
			return true
		})
	}

	reassigned := make(map[*types.Var]struct{}, len(reassignments))
	for _, variable := range reassignments {
		reassigned[variable] = struct{}{}
	}

	targets := make(map[*types.Var]*ast.Ident, len(declarations))
	for _, declaration := range declarations {
		if _, ok := reassigned[declaration.variable]; ok {
			continue
		}
		if isStaticFuncValueTarget(info, declaration.variable, declaration.target) {
			targets[declaration.variable] = declaration.target
		}
	}

	r.functionContext.funcValueTargets = targets
	return targets
}

// LiftFromPath takes a `path` of assertion nodes, and searches for it in the assertion tree rooted
// at `rootNode`. If found, it removes that tree and returns its root as `node`, with `ok` = true.
// If not found, it returns `node`, `ok` = nil, false
//
// This is used as the first half of an assignment between trackable expressions. The two halves are
// kept separate to allow them to be separated into two parallel phases in the case of multiple
// assignments, but for illustrative purposes, here is how a self-contained single assignment method
// would look:
//
// ```
//
//	func (rootNode *RootAssertionNode) AddAssignment(dstpath, srcpath TrackableExpr) {
//		node, ok := rootNode.LiftFromPath(dstpath)
//		if ok {
//			rootNode.LandAtPath(srcpath, node)
//		}
//	}
//
// ```
func (r *RootAssertionNode) LiftFromPath(path TrackableExpr) (AssertionNode, bool) {
	if path != nil {
		node, whichChild := r.lookupPath(path)
		if node != nil {
			detachFromParent(node, whichChild)
			return node, true
		}
	}
	return nil, false
}

// LandAtPath takes a `path` of assertion nodes, and another target `node`, and places that target
// into the assertion tree rooted at `rootNode` at the location specified by `path`. It fails only
// if `path` is nil.
//
// This is used as the second half of an assignment between trackable expressions. For information on
// why this is done, and an example of how to complete an entire assignment, see `LiftFromPath`'s
// documentation.
func (r *RootAssertionNode) LandAtPath(path TrackableExpr, node AssertionNode) {
	if path != nil {
		newRoot := r.linkPath(path, node.ConsumeTriggers())
		lastNode := path[len(path)-1]

		// To restrict the assertion tree from growing unboundedly, we add node.children to `newNode` iff
		// they are not equal to `newNode` itself.
		var childrenToAdd []AssertionNode
		for _, child := range node.Children() {
			if !r.eqNodes(child, lastNode) {
				childrenToAdd = append(childrenToAdd, child)
			}
		}
		lastNode.SetChildren(childrenToAdd)

		r.mergeInto(r, newRoot)
	}
}

// RootFunc is a function type taking a RootAssertionNode pointer as a parameter
type RootFunc = func(*RootAssertionNode)

// ProcessEntry is called when an assertion tree is known to have reached the entry to its function
// It takes any remaining assertions (consumeTriggers) and conclusively resolves them
// (see for len(self.Children()) > 0) condition by:
// - producing all parameters to the function from their appropriate annotations (paramAnnotationKey)
// - producing all non-parameter variables as definitely nil (noVarAssign)
// - producing all remaining function assertions according to their annotation (retAnnotationKey)
func (r *RootAssertionNode) ProcessEntry() {
	for len(r.Children()) > 0 {
		child := r.Children()[0]
		builtExpr := child.BuildExpr(nil)

		if r.functionContext.functionConfig.EnableStructInitCheck {
			// process field Assertion nodes of function parameters
			r.addProductionsForParamFields(child, builtExpr)
		}

		if r.functionContext.functionConfig.EnableStructInitV2 {
			r.addParamFieldProducers(builtExpr)
		}

		r.AddProduction(&annotation.ProduceTrigger{
			Annotation: child.DefaultTrigger(),
			Expr:       builtExpr,
		})
	}

	// filter triggers for error return handling -- intra-procedural
	if typeshelper.FuncIsErrReturning(r.FuncObj().Signature()) {
		r.triggers, _ = FilterTriggersForErrorReturn(
			r.triggers,
			func(p *annotation.ProduceTrigger) ProducerNilability {
				kind := p.Annotation.Kind()
				switch kind {
				case annotation.Always:
					return ProducerIsNil
				case annotation.Never:
					return ProducerIsNonNil
				default:
					return ProducerNilabilityUnknown
				}
			},
		)
	}

	for i := range r.triggers {
		r.triggers[i] = CheckGuardOnFullTrigger(r.triggers[i])
	}
}

// performs a shallow comparison of two nodes - doesn't recur into their subtrees and doesn't look at triggers
// invariant on AssertionNodes is that this can never hold between any two of their distinct children
func (r *RootAssertionNode) shallowEqNodes(left, right AssertionNode) bool {
	switch left := left.(type) {
	case *RootAssertionNode:
		right, ok := right.(*RootAssertionNode)
		if !ok {
			return false
		}
		if left.FuncDecl() != right.FuncDecl() {
			return false
		}
	case *varAssertionNode:
		right, ok := right.(*varAssertionNode)
		if !ok {
			return false
		}
		if left.decl != right.decl {
			return false
		}
	case *fldAssertionNode:
		right, ok := right.(*fldAssertionNode)
		if !ok {
			return false
		}
		if left.decl != right.decl {
			return false
		}
	case *funcAssertionNode:
		right, ok := right.(*funcAssertionNode)
		if !ok {
			return false
		}
		if left.decl != right.decl {
			return false
		}
		// Parameter-sourced results at different call locations cannot share assertion nodes.
		if r.functionContext.functionConfig.EnableStructInitV2 &&
			left.call != nil && right.call != nil && left.call.Pos() != right.call.Pos() {
			sources := r.functionContext.boundaryFieldEffects.ReturnParamSources(left.decl)
			if _, ok := sources.ParamPathFromResultPath(0, annotation.FieldPath{}); ok {
				return false
			}
		}
		if len(left.args) != len(right.args) {
			return false
		}
		for i := range left.args {
			if right.args == nil {
				// TODO: remove this when  is implemented and we can replace it with a real suppression
				return false
			}
			if !r.eqStable(left.args[i], right.args[i]) {
				return false
			}
		}
	case *indexAssertionNode:
		right, ok := right.(*indexAssertionNode)
		if !ok {
			return false
		}
		if !r.eqStable(left.index, right.index) {
			return false
		}
	default:
		panic("unrecognized node type")
	}
	return true
}

// compares full equality, used as fixed point condition for iteration
func (r *RootAssertionNode) eqNodes(left, right AssertionNode) bool {
	if !r.shallowEqNodes(left, right) ||
		!annotation.ConsumeTriggerSlicesEq(left.ConsumeTriggers(), right.ConsumeTriggers()) ||
		len(left.Children()) != len(right.Children()) {
		return false
	}
	if lroot, ok := left.(*RootAssertionNode); ok {
		if rroot, ok := right.(*RootAssertionNode); ok {
			if !annotation.FullTriggerSlicesEq(lroot.triggers, rroot.triggers) {
				return false
			}
		} else {
			// nodes have different types!
			return false
		}
	}
lsearch:
	for _, lchild := range left.Children() {
		for _, rchild := range right.Children() {
			if r.eqNodes(lchild, rchild) {
				continue lsearch
			}
		}
		return false
	}
	return true
}

// checks if a builtin - e.g. "new" or "make"
func (r *RootAssertionNode) isBuiltIn(ident *ast.Ident) bool {
	_, ok := r.ObjectOf(ident).(*types.Builtin)
	return ok
}

// builtInConversionFuncBasicType checks if it is a built-in conversion function call, such as `string(x)`.
// If yes returns the basic type object, otherwise nil.
func (r *RootAssertionNode) builtInConversionFuncBasicType(call *ast.CallExpr) (b *types.Basic) {
	if ident := asthelper.FuncIdentFromCallExpr(call); ident != nil {
		if obj := r.ObjectOf(ident); obj != nil {
			if tname, ok := obj.(*types.TypeName); ok {
				b, _ = tname.Type().(*types.Basic)
			}
		}
	}
	return
}

// appendsElement returns true if expr is a call of the builtin append with at least one element, e.g.,
// `append(s, x)`, whose result is never nil. This is not known for `append(s, t...)`.
func (r *RootAssertionNode) appendsElement(expr ast.Expr) bool {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok || len(call.Args) < 2 || call.Ellipsis.IsValid() {
		return false
	}
	fun, ok := call.Fun.(*ast.Ident)
	return ok && r.ObjectOf(fun) == typeshelper.BuiltinAppend
}

// checks if a constant - e.g. "true"
func (r *RootAssertionNode) isConst(ident *ast.Ident) bool {
	_, ok := r.ObjectOf(ident).(*types.Const)
	return ok
}

// checks if the literal value nil
func (r *RootAssertionNode) isNil(ident *ast.Ident) bool {
	// sometimes we have to insert freshly created nil literal ast nodes, so we add this check to make
	// sure they're handled
	// it's sound because nil is a reserved name, so if an object is named nil it really has to be nil
	// the case handled below takes care of known compile time aliases of nil
	if ident.Name == "nil" {
		return true
	}

	_, ok := r.ObjectOf(ident).(*types.Nil)
	return ok
}

// checks if this expression is an instance of types.Func
// this condition holds only for functions defined in the source - not builtins
func (r *RootAssertionNode) isFunc(ident *ast.Ident) bool {
	_, ok := r.ObjectOf(ident).(*types.Func)
	return ok
}

// checks if this expression is an instance of types.Var
func (r *RootAssertionNode) isVariable(ident *ast.Ident) bool {
	_, ok := r.ObjectOf(ident).(*types.Var)
	return ok
}

// checks if this is a package name
func (r *RootAssertionNode) isPkgName(expr ast.Expr) bool {
	if ident, ok := expr.(*ast.Ident); ok {
		_, ok := r.ObjectOf(ident).(*types.PkgName)
		return ok
	}
	return false
}

// checks if this is a type name
func (r *RootAssertionNode) isTypeName(expr ast.Expr) bool {
	if ident, ok := expr.(*ast.Ident); ok {
		_, ok := r.ObjectOf(ident).(*types.TypeName)
		return ok
	}
	return false
}

// checks if an expression is a type
func (r *RootAssertionNode) isType(expr ast.Expr) bool {
	return r.Pass().TypesInfo.Types[expr].IsType()
}

// isSafeSlicing returns if the given slice expression is a special case that will not cause panic
// even when the slice itself is nil. This holds when each of the present low, high, and max indices
// provably evaluates to zero for a nil slice. Besides compile-time zero indices (e.g., [:0], [:0:0],
// [0:0:0]), this also covers indices bounded by the length of the slice (e.g., `x[:len(x)]` or
// `x[:min(len(x), 100)]`), since len(x) == 0 for a nil slice forces such indices to zero.
//
// Indices bounded by the capacity of the slice (e.g., `x[:cap(x)]`) are equally zero for a nil
// slice, but they are only accepted when the low index is absent or zero. Only then does
// ParseExprAsProducer give the result the nilability of the original slice; with a possibly
// nonzero low index (e.g., `x[cap(x):]` or `x[len(x):cap(x)]`) the result would be treated as
// nonnil, so accepting the slicing would hide that a nil slice yields a nil result.
func (r *RootAssertionNode) isSafeSlicing(expr *ast.SliceExpr) bool {
	allowCap := expr.Low == nil || r.Pass().IsZero(expr.Low)
	return r.isSafeSliceIndex(expr.Low, expr.X, allowCap) &&
		r.isSafeSliceIndex(expr.High, expr.X, allowCap) &&
		r.isSafeSliceIndex(expr.Max, expr.X, allowCap)
}

// isSafeSliceIndex returns true if `index` is safe to use as a slicing index for the potentially
// nil slice `slice`, meaning it provably evaluates to zero when `slice` is nil. An absent index
// (nil) and a compile-time zero are always safe, as is an index that is provably bounded by the
// length of `slice` (see isLengthBoundedSliceIndex). If allowCap is true, `cap(slice)` counts as
// length-bounded too.
func (r *RootAssertionNode) isSafeSliceIndex(index, slice ast.Expr, allowCap bool) bool {
	return index == nil || r.Pass().IsZero(index) || r.isLengthBoundedSliceIndex(index, slice, allowCap)
}

// isLengthBoundedSliceIndex returns true if `index` is provably bounded by the length of `slice`,
// i.e., `index <= len(slice)`. Since a nil slice has len == 0, such an index evaluates to zero when
// the slice is nil, making the slicing safe. The recognized patterns are `len(slice)`, `cap(slice)`
// (only if allowCap is true), `min(...)` where at least one argument is length-bounded, and
// `max(...)` where every argument is length-bounded.
func (r *RootAssertionNode) isLengthBoundedSliceIndex(index, slice ast.Expr, allowCap bool) bool {
	call, ok := ast.Unparen(index).(*ast.CallExpr)
	if !ok {
		return false
	}
	fun, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	switch r.ObjectOf(fun) {
	case typeshelper.BuiltinLen:
		// `len(slice)`, where the argument is the same slice expression being sliced, is zero for a
		// nil slice.
		return len(call.Args) == 1 && r.eqStable(call.Args[0], slice)
	case typeshelper.BuiltinCap:
		// `cap(slice)`, where the argument is the same slice expression being sliced, is zero for a
		// nil slice as well.
		return allowCap && len(call.Args) == 1 && r.eqStable(call.Args[0], slice)
	case typeshelper.BuiltinMin:
		// `min(...)` is length-bounded if at least one of its arguments is.
		for _, arg := range call.Args {
			if r.isLengthBoundedSliceIndex(arg, slice, allowCap) {
				return true
			}
		}
	case typeshelper.BuiltinMax:
		// `max(...)` is length-bounded only if all of its arguments are.
		for _, arg := range call.Args {
			if !r.isLengthBoundedSliceIndex(arg, slice, allowCap) {
				return false
			}
		}
		return len(call.Args) > 0
	}
	return false
}

// This function defines whether an expression is `stable` - i.e. whether we assume it constant
// across multiple syntactic accesses. This obviously includes literal expressions closed under
// builtin logical and arithmetic expressions, but, by assumption, includes function calls and
// indexes by other `stable` expressions
func (r *RootAssertionNode) isStable(expr ast.Expr) bool {
	switch expr := expr.(type) {
	case *ast.BasicLit:
		return true
	case *ast.BinaryExpr:
		return r.isStable(expr.X) && r.isStable(expr.Y)
	case *ast.UnaryExpr:
		return r.isStable(expr.X)
	case *ast.ParenExpr:
		return r.isStable(expr.X)
	case *ast.CallExpr:
		for _, arg := range expr.Args {
			if !r.isStable(arg) {
				return false
			}
		}
		return r.isStable(expr.Fun)
	case *ast.Ident:
		// There are three cases in which we admit an identifier is a stable:
		// if it is a builtin name, if it is a function name, or if it is const.
		// Package is considered a special case of ident to suppport selector expressions used to access stable
		// expressions, such as constants declared in another package (e.g., pkg.Const)
		if r.isBuiltIn(expr) || r.isConst(expr) || r.isNil(expr) || r.isPkgName(expr) {
			return true
		}

		// TODO: check for function names
		return false
	case *ast.SelectorExpr:
		return r.isStable(expr.Sel) && r.isStable(expr.X)
	default:
		return false
	}
}

// constExprValue returns the compile-time constant value and effective type of expr, or of an
// unchanged local variable initialized with a compile-time constant.
func (r *RootAssertionNode) constExprValue(expr ast.Expr) (constValue, bool) {
	info := r.Pass().TypesInfo
	if tv, ok := info.Types[expr]; ok && tv.Value != nil && tv.Value.Kind() != constant.Unknown && tv.Type != nil {
		return constValue{value: tv.Value, typ: types.Default(tv.Type)}, true
	}
	if ident, ok := expr.(*ast.Ident); ok {
		if variable, ok := r.ObjectOf(ident).(*types.Var); ok {
			cv, ok := r.functionContext.localVars().unchangedConsts[variable]
			return cv, ok
		}
	}
	return constValue{}, false
}

// equalConstValues reports whether two constant values have identical effective types and equal
// values without risking a kind-mismatch panic in constant.Compare.
func equalConstValues(left, right constValue) bool {
	if !types.Identical(left.typ, right.typ) {
		return false
	}
	lk, rk := left.value.Kind(), right.value.Kind()
	if lk == constant.Unknown || rk == constant.Unknown {
		return false
	}
	if lk != rk {
		isNum := func(k constant.Kind) bool {
			return k == constant.Int || k == constant.Float || k == constant.Complex
		}
		if !isNum(lk) || !isNum(rk) {
			return false
		}
	}
	return constant.Compare(left.value, token.EQL, right.value)
}

// Between two stable expressions, check if we expect them to produce the same value
// precondition: isStable(left) && isStable(right), then checks if left and right are equal
func (r *RootAssertionNode) eqStable(left, right ast.Expr) bool {
	left = ast.Unparen(left)
	right = ast.Unparen(right)

	// Match compile-time constants and unchanged local variables initialized with compile-time
	// constants by effective type and value (e.g., `key := "a"` vs `"a"`), while keeping
	// shadowed constants with different values distinct.
	if lcv, lok := r.constExprValue(left); lok {
		if rcv, rok := r.constExprValue(right); rok {
			return equalConstValues(lcv, rcv)
		}
	}

	switch left := left.(type) {
	case *ast.BasicLit:
		if right, ok := right.(*ast.BasicLit); ok {
			return left.Value == right.Value
		}
		return false
	case *ast.BinaryExpr:
		if right, ok := right.(*ast.BinaryExpr); ok {
			return left.Op == right.Op &&
				r.eqStable(left.X, right.X) && r.eqStable(left.Y, right.Y)
		}
		return false
	case *ast.UnaryExpr:
		if right, ok := right.(*ast.UnaryExpr); ok {
			// Each channel receive (`<-ch`) takes a separate value from the channel, so two receive
			// expressions never denote the same value, even when they are syntactically identical.
			if left.Op == token.ARROW || right.Op == token.ARROW {
				return false
			}
			return left.Op == right.Op && r.eqStable(left.X, right.X)
		}
		return false
	case *ast.CallExpr:
		if right, ok := right.(*ast.CallExpr); ok {
			if len(left.Args) != len(right.Args) {
				return false
			}
			for i := range left.Args {
				if !r.eqStable(left.Args[i], right.Args[i]) {
					return false
				}
			}

			// Check if the call expr is a built-in conversion function, e.g., `string(x)`
			leftBasic := r.builtInConversionFuncBasicType(left)
			rightBasic := r.builtInConversionFuncBasicType(right)
			if leftBasic != nil && rightBasic != nil {
				return leftBasic == rightBasic
			}

			return r.eqStable(left.Fun, right.Fun)
		}
		return false
	case *ast.Ident:
		if right, ok := right.(*ast.Ident); ok {
			// if the two identifiers are special values, just check them for string equality
			if (r.isNil(left) && r.isNil(right)) ||
				(r.isBuiltIn(left) && r.isBuiltIn(right)) ||
				(r.isConst(left) && (r.isConst(right))) ||
				(r.isPkgName(left) && r.isPkgName(right)) {
				return left.Name == right.Name
			}
			rightVarObj, rightOk := r.ObjectOf(right).(*types.Var)
			leftVarObj, leftOk := r.ObjectOf(left).(*types.Var)

			if !rightOk || !leftOk {
				return false // here, we have eliminated all of the cases in which
				// non-variable identifiers can be equal, so if either side is a
				// non-variable then the sides are not equal
			}
			// if they are variables, check them for declaration equality
			return leftVarObj == rightVarObj
		}
		return false
	case *ast.SelectorExpr:
		if right, ok := right.(*ast.SelectorExpr); ok {
			return r.eqStable(left.Sel, right.Sel) && r.eqStable(left.X, right.X)
		}
		return false
	case *ast.IndexExpr:
		if right, ok := right.(*ast.IndexExpr); ok {
			return r.eqStable(left.X, right.X) && r.eqStable(left.Index, right.Index)
		}
		return false
	default:
		return false
	}
}

// precondition: shallowEqNodes(left, right), then copies remaining data from RIGHT INTO LEFT
func (r *RootAssertionNode) mergeInto(left, right AssertionNode) {
	if !r.shallowEqNodes(left, right) {
		panic("mergeInto is meaningless and erroneous for non-shallow-eq nodes")
	}
	// merge in consumers
	left.SetConsumeTriggers(
		annotation.MergeConsumeTriggerSlices(
			left.ConsumeTriggers(),
			right.ConsumeTriggers()))

	if left, lok := left.(*RootAssertionNode); lok {
		right := right.(*RootAssertionNode)
		left.triggers = annotation.MergeFullTriggers(left.triggers, right.triggers...)
	}

	// merge in children
rchildloop:
	for _, rchild := range right.Children() {
		for _, lchild := range left.Children() {
			if r.shallowEqNodes(lchild, rchild) {
				r.mergeInto(lchild, rchild)
				continue rchildloop
			}
		}
		// no existing matching child found, so add one
		freshrchild := CopyNode(rchild)
		freshrchild.SetParent(left)
		left.SetChildren(append(left.Children(), freshrchild))
	}
}
