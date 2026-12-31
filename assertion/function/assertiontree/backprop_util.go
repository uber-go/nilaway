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
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"

	"go.uber.org/nilaway/annotation"
	"go.uber.org/nilaway/guard"
	"go.uber.org/nilaway/hook"
	"go.uber.org/nilaway/util/analysishelper"
	"go.uber.org/nilaway/util/asthelper"
	"go.uber.org/nilaway/util/typeshelper"
	"golang.org/x/tools/go/cfg"
)

// If `block` is a conditional branch (e.g. an if statement), return the expression on which it
// branches, otherwise return nil.
// nilable(result 0)
func getConditional(block *cfg.Block) ast.Expr {
	// TODO: Nilness check for `block` is currently needed due to a FP, but should not be needed
	//  after  is implemented.
	if block == nil || len(block.Nodes) == 0 || len(block.Succs) != 2 {
		return nil
	}
	if expr, ok := block.Nodes[len(block.Nodes)-1].(ast.Expr); ok {
		return expr
	}

	return nil
}

// If `block` is the precursor to a range statement, return the expression being ranged over,
// otherwise return nil.
//
// This function matches on two cases:
//   - a block terminating with an `*ast.AssignStmt` whose singular rhs is an `*ast.UnaryExpr` with operation
//     `token.RANGE` - i.e. `[x | x, y] = range z`
//   - a block terminating with an `*ast.UnaryExpr` directly, whose operation is `token.RANGE`
//
// Both of these forms are inserted during the pass in assertion.markRangeStatements when that pass
// determines it has found the output of CFG-parsing an `*ast.RangeStmt`. These two functions can thus
// be seen as a direct input/output pair.
//
// nilable(result 0)
func getRangeExpr(block *cfg.Block) ast.Expr {
	if numNodes := len(block.Nodes); numNodes > 0 {
		lastNode := block.Nodes[numNodes-1]
		if assignStmt, ok := lastNode.(*ast.AssignStmt); ok && len(assignStmt.Rhs) == 1 {
			// if we are in the former case described above, strip the assignment and focus only on
			// its rhs
			lastNode = assignStmt.Rhs[0]
		}
		// check that the last node, or the rhs of the last node if it is an assignment, is a range expression
		if unaryExpr, ok := lastNode.(*ast.UnaryExpr); ok && unaryExpr.Op == token.RANGE {
			// we've matched the given block with one of the two desired cases, so we return
			// the expression being ranged over
			return unaryExpr.X
		}
	}
	return nil
}

// a preprocessPair bundles a function `trueBranchFunc` that modifies a *RootAssertionNode from the true
// branch of a conditional with a function `falseBranchFunc` that modifies the false branch
type preprocessPair struct {
	trueBranchFunc  RootFunc
	falseBranchFunc RootFunc
}

const knownNilableErrFunc = "sometimesErrs"

// exprCallsKnownNilableErrFunc checks if expression calls a function that we know to be nilable without
// needing to consult annotations.
//
// The best mechanism for this would be to somehow expose a fixed library function that serves this
// purpose, but for now, we simply check that it has the special name "sometimesErrs" set above through
// the constant `knownNilableErrFunc`
func exprCallsKnownNilableErrFunc(expr ast.Expr) bool {
	callExpr, ok := expr.(*ast.CallExpr)

	if !ok {
		return false
	}

	ident := asthelper.FuncIdentFromCallExpr(callExpr)

	if ident == nil {
		// no ident - anonymous function
		return false
	}

	return ident.String() == knownNilableErrFunc
}

// For a return statement - make sure all returned results are computable by generating the
// appropriate assertions, and consume each as the respective return number of that function
// this indicates the "normal" case of backprop across return statements, and is called
// from backpropAcrossReturn when the interesting cases like a one-to-many return are eliminated.
// Much of the logic in this function deals with error-returning functions
// in particular, this function is responsible for splitting returns into the cases:
// 1: Normal Return - all results yield consume triggers eventually enforcing their annotated/inferred nilability
// 2: Error Return - consume triggers are created based on the error contract. i.e., based on the nilabiity status of the error return expression
// 3. Ok return - consume triggers are created based on the nilability status of the boolean (`ok`) return expression
func computeAndConsumeResults(rootNode *RootAssertionNode, node *ast.ReturnStmt) error {
	// no matter what case the consumption of these returns ends up as - each must be computed
	for i := range node.Results {
		rootNode.AddComputation(node.Results[i])
	}

	if len(node.Results) == 0 {
		// check if this is a named return case -- where an empty *ast.ReturnStmt shows up even in functions that have
		// a nonzero number of results
		funcSigResults := rootNode.FuncDecl().Type.Results
		if funcSigResults != nil && len(funcSigResults.List) > 0 {
			// flatten return variables in the signature
			results := make([]ast.Expr, 0)
			for _, field := range funcSigResults.List {
				for _, retVariable := range field.Names {
					results = append(results, retVariable)
				}
			}

			if rootNode.functionContext.functionConfig.EnableStructInitV2 {
				rootNode.bindReturnFieldsToContext(results, true /* isNamedReturn */)
			}

			// if the function has named error return variable, then handle specially using the error handling logic
			if ok := handleErrorReturns(rootNode, node, results, true /* isNamedReturn */); ok {
				return nil
			}

			if ok := handleBooleanReturns(rootNode, node, results, true /* isNamedReturn */); ok {
				return nil
			}

			// below is the normal handling for named return variables
			for i, retVariable := range results {
				retKey := annotation.RetKeyFromRetNum(rootNode.ObjectOf(rootNode.FuncNameIdent()).(*types.Func), i)

				// default handling if retVariable is not a blank identifier (e.g., i *int)
				if !asthelper.IsEmptyExpr(retVariable) {
					addReturnConsumers(rootNode, node, retVariable, retKey, true /* isNamedReturn */)

					if rootNode.functionContext.functionConfig.EnableStructInitCheck {
						rootNode.addConsumptionsForFieldsOfReturns(results[i], i)
					}
				} else {
					// special handling if retVariable is a blank identifier (e.g., _ *int)
					if !rootNode.Pass().ExprBarsNilness(retVariable) {
						producer := &annotation.ProduceTrigger{
							Annotation: &annotation.BlankVarReturn{ProduceTriggerTautology: &annotation.ProduceTriggerTautology{}},
							Expr:       retVariable,
						}
						fullTrigger := annotation.FullTrigger{
							Producer: producer,
							Consumer: &annotation.ConsumeTrigger{
								Annotation: &annotation.UseAsReturn{
									TriggerIfNonNil: &annotation.TriggerIfNonNil{
										Ann: retKey},
									IsNamedReturn: true,
									RetStmt:       node,
								},
								Expr:   retVariable,
								Guards: guard.NoGuards(),
							},
						}
						rootNode.AddNewTriggers(fullTrigger)
					}
				}
			}
		}
		return nil
	}

	if len(node.Results) == 1 {
		if tupleResult, ok := rootNode.Pass().TypesInfo.Types[node.Results[0]].Type.(*types.Tuple); ok && tupleResult.Len() > 1 {
			// We're returning a multiply returning function, but one that couldn't be parsed in
			// backpropAcrossReturn (for example, a callback variable: `return cb()`), so there
			// is no consumption we can compute here. This return path must still be recorded
			// for always-safe tracking, though: without a tracking trigger for it, the
			// inference engine would see only the other return paths and could conclude that
			// a result is non-nil on every path even though this call can return nil. Record
			// a blocking (potentially nil) tracking trigger for each guarded result instead.
			sig := rootNode.FuncObj().Signature()
			if typeshelper.FuncIsErrReturning(sig) || typeshelper.FuncIsOkReturning(sig) {
				for i := 0; i < tupleResult.Len()-1; i++ {
					if typeshelper.TypeBarsNilness(sig.Results().At(i).Type()) {
						continue
					}
					addAlwaysSafeBlockingTrigger(rootNode, node.Results[0], i, node, false, /* isNamedReturn */
						&annotation.ProduceTriggerTautology{})
				}
			}
			return nil
		}
	}

	n := typeshelper.FuncNumResults(rootNode.FuncObj())
	if len(node.Results) != n {
		return fmt.Errorf(
			"ERROR: function %s returns %d results where signature indicates it should return %d",
			rootNode.FuncDecl().Name.Name, len(node.Results), n,
		)
	}

	if ok := handleErrorReturns(rootNode, node, node.Results, false /* isNamedReturn */); ok {
		return nil
	}
	if ok := handleBooleanReturns(rootNode, node, node.Results, false /* isNamedReturn */); ok {
		return nil
	}

	// we've excluded all abnormal cases - here, just really consume each result as a return value
	for i := range node.Results {
		retKey := annotation.RetKeyFromRetNum(rootNode.ObjectOf(rootNode.FuncNameIdent()).(*types.Func), i)
		addReturnConsumers(rootNode, node, node.Results[i], retKey, false /* isNamedReturn */)

		if rootNode.functionContext.functionConfig.EnableStructInitCheck {
			rootNode.addConsumptionsForFieldsOfReturns(node.Results[i], i)
		}
	}

	return nil
}

// isErrorReturnNil returns true if the error return is guaranteed to be nil, false otherwise
func isErrorReturnNil(rootNode *RootAssertionNode, errRet ast.Expr) bool {
	if ident, ok := errRet.(*ast.Ident); ok && rootNode.isNil(ident) {
		// error return is the literal nil
		return true
	}

	// check for false cases where error return value may be nil
	if asthelper.IsEmptyExpr(errRet) {
		// error result is a blank named return ("_ error"), so it's always nil
		return true
	}

	if exprCallsKnownNilableErrFunc(errRet) {
		// error value is the return of a known nilable function
		return true
	}
	return false
}

// isErrorReturnNonnil returns true if the error return is guaranteed to be nonnil, false otherwise
func isErrorReturnNonnil(rootNode *RootAssertionNode, errRet ast.Expr) bool {
	// The error value's type is not inhabited by nil (e.g., a named basic type such as
	// `type Error string`), so it can never be nil.
	if rootNode.Pass().ExprBarsNilness(errRet) {
		return true
	}
	// The error value is a custom error type (struct or pointer-to-struct), e.g. a returned
	// `&MyErr{}` or `MyErr{}`. Such values are assumed non-nil: a concrete value boxed into the
	// error interface yields a non-nil interface.
	if t := rootNode.Pass().TypesInfo.TypeOf(errRet); typeshelper.AsDeeplyStruct(t) != nil {
		return true
	}
	// The error value is the return of a hook-modeled function known to produce a non-nil error.
	if callExpr, ok := errRet.(*ast.CallExpr); ok {
		if hook.AssumeReturn(rootNode.Pass(), callExpr) != nil {
			return true
		}
	}

	return false
}

// handleErrorReturns handles the special case for error returning functions (n-th result of type `error` which guards at least one of the first n-1 non-error results).
// It generates consumers by applying the error contract:
// (1) if error return value = nil, create consumers for the non-error returns
// (2) if error return value = non-nil, create consumer for error return
// (3) if error return value = unknown, create consumers for all returns (error and non-error), and defer applying of the error contract when the nilability status is known, such as at `ProcessEntry`
//
// Note that `results` should be explicitly passed since `retStmt` of a named return will contain no results
func handleErrorReturns(rootNode *RootAssertionNode, retStmt *ast.ReturnStmt, results []ast.Expr, isNamedReturn bool) bool {
	if !typeshelper.FuncIsErrReturning(rootNode.FuncObj().Signature()) {
		return false
	}

	errRetIndex := len(results) - 1
	errRetExpr := results[errRetIndex]     // n-th expression
	nonErrRetExpr := results[:errRetIndex] // n-1 expressions

	// default tracking to support potential "always safe" cases
	createReturnConsumersForAlwaysSafe(rootNode, nonErrRetExpr, retStmt, isNamedReturn)

	// check if the error return is at all guarding any nilable returns, such as pointers, maps, and slices
	if isErrorReturnNil(rootNode, errRetExpr) {
		// if error is the only return expression in the statement, then create a consumer for it, else create consumers for the non-error return expressions
		if len(nonErrRetExpr) == 0 {
			createConsumerForErrorReturn(rootNode, errRetExpr, errRetIndex, retStmt, isNamedReturn)
		} else {
			// create general return consume triggers for all n-1 (non-error) return expressions
			createGeneralReturnConsumers(rootNode, nonErrRetExpr, retStmt, isNamedReturn)
		}

		// TODO: handle struct init in the context of error return in a better way in a follow up diff
		if rootNode.functionContext.functionConfig.EnableStructInitCheck {
			for i := range results {
				rootNode.addConsumptionsForFieldsOfReturns(results[i], i)
			}
		}
	} else if isErrorReturnNonnil(rootNode, errRetExpr) {
		// create consume trigger for only the error return
		createConsumerForErrorReturn(rootNode, errRetExpr, errRetIndex, retStmt, isNamedReturn)
	} else {
		// the nilability of error return is unknown, hence create special consume triggers for all returns
		createSpecialConsumersForAllReturns(rootNode, nonErrRetExpr, errRetExpr, errRetIndex, retStmt, isNamedReturn)

		// TODO: handle struct init in the context of error return in a better way in a follow up diff
		if rootNode.functionContext.functionConfig.EnableStructInitCheck {
			for i := range results {
				rootNode.addConsumptionsForFieldsOfReturns(results[i], i)
			}
		}
	}
	return true
}

// handleBooleanReturns handles the special case for boolean (`ok`) returning functions (n-th result of type `bool`
// which guards at least one of the first n-1 non-bool results). Similar to the handling of error returning functions,
// for boolean returns, we generate consumers by applying the following boolean contract:
// (1) if boolean return value = true, create consumers for the non-boolean returns
// TODO: currently we support only explicit boolean returns (i.e., `return r0, r1, ..., {true|false}`). We should also support implicit boolean returns, i.e., `return` or `return <expr>` in the future.
//
// handleBooleanReturns returns true if the above contract is satisfied and consumers are created, false otherwise
func handleBooleanReturns(rootNode *RootAssertionNode, retStmt *ast.ReturnStmt, results []ast.Expr, isNamedReturn bool) bool {
	// FuncIsOkReturning checks that the length of the results defined for the current function is at least 2, and that
	// the last return type is a boolean, the value of which can be determined at compile time (e.g., return true)
	if !typeshelper.FuncIsOkReturning(rootNode.FuncObj().Signature()) {
		return false
	}

	nRetIndex := len(results) - 1
	nRetExpr := results[nRetIndex]          // n-th expression
	nMinusOneRetExpr := results[:nRetIndex] // n-1 expressions

	// check if the return statement is of the currently supported explicit boolean return form (`return ..., {true|false}`)
	typeAndValue, ok := rootNode.Pass().TypesInfo.Types[nRetExpr]
	if !ok {
		return false
	}
	val, ok := constant.Val(typeAndValue.Value).(bool)
	if !ok {
		return false
	}

	// default tracking to support potential "always safe" cases
	createReturnConsumersForAlwaysSafe(rootNode, nMinusOneRetExpr, retStmt, isNamedReturn)

	// If return is "true", then track its n-1 returns. Create return consume triggers for all n-1 return expressions.
	// If return is "false", then do nothing, since we don't track boolean values.
	if val {
		createGeneralReturnConsumers(rootNode, nMinusOneRetExpr, retStmt, isNamedReturn)
	}
	return true
}

// createConsumerForErrorReturn creates a consumer for the error return enforcing it to be non-nil
func createConsumerForErrorReturn(rootNode *RootAssertionNode, errRetExpr ast.Expr, errRetIndex int, retStmt *ast.ReturnStmt, isNamedReturn bool) {
	rootNode.AddConsumption(&annotation.ConsumeTrigger{
		Annotation: &annotation.UseAsErrorResult{
			TriggerIfNonNil: &annotation.TriggerIfNonNil{
				Ann: annotation.RetKeyFromRetNum(rootNode.FuncObj(), errRetIndex),
			},
			IsNamedReturn: isNamedReturn,
			RetStmt:       retStmt,
		},
		Expr:   errRetExpr,
		Guards: guard.NoGuards(),
	})
}

// createGeneralReturnConsumers creates general return consumers for the non-return expressions in the return statement
func createGeneralReturnConsumers(rootNode *RootAssertionNode, results []ast.Expr, retStmt *ast.ReturnStmt, isNamedReturn bool) {
	for i := range results {
		// don't do anything if the expression is a blank identifier ("_")
		if asthelper.IsEmptyExpr(results[i]) {
			continue
		}
		rootNode.AddConsumption(&annotation.ConsumeTrigger{
			Annotation: &annotation.UseAsReturn{
				TriggerIfNonNil: &annotation.TriggerIfNonNil{
					Ann: annotation.RetKeyFromRetNum(rootNode.FuncObj(), i)},
				IsNamedReturn: isNamedReturn,
				RetStmt:       retStmt},
			Expr:   results[i],
			Guards: guard.NoGuards(),
		})
	}
}

// addAlwaysSafeBlockingTrigger records an always-safe tracking trigger whose producer is
// potentially nil, so the inference engine cannot conclude that the result at retNum is
// non-nil on every return path. It is used for return paths whose returned value cannot be
// tracked precisely (a multi-value call through a callback, a blank named result on a bare
// return, or a named result that deferred code can overwrite after the return values are
// set): recording the path as potentially nil keeps the always-safe conclusion sound without
// affecting the normal consumers for the return.
func addAlwaysSafeBlockingTrigger(rootNode *RootAssertionNode, expr ast.Expr, retNum int, retStmt *ast.ReturnStmt, isNamedReturn bool, producer annotation.ProducingAnnotationTrigger) {
	rootNode.AddNewTriggers(annotation.FullTrigger{
		Producer: &annotation.ProduceTrigger{
			Annotation: producer,
			Expr:       expr,
		},
		Consumer: &annotation.ConsumeTrigger{
			Annotation: &annotation.UseAsReturn{
				TriggerIfNonNil: &annotation.TriggerIfNonNil{
					Ann: &annotation.RetAnnotationKey{
						FuncDecl: rootNode.FuncObj(),
						RetNum:   retNum,
					},
				},
				IsNamedReturn:        isNamedReturn,
				IsTrackingAlwaysSafe: true,
				RetStmt:              retStmt},
			Expr:   expr,
			Guards: guard.NoGuards(),
		},
	})
}

// namedResultMutations collects the indices of named results that closure code can
// overwrite, split by when the overwriting code can run relative to the return values
// being set:
//
//   - afterReturn: assignments inside a closure that may run after the return values
//     are set (deferred, launched with go, stored, passed as an argument, returned,
//     and so on), and address-taken named results, which any holder of the pointer can
//     overwrite at any time. The value tracked at a return statement is only the
//     pre-defer value, so such results must not be treated as always-safe on any
//     return path.
//   - synchronous: assignments inside a closure that is invoked immediately, so it
//     completes before execution continues in the enclosing function. Such a closure
//     cannot overwrite a value that a later explicit return assigns to the named
//     result, but it can overwrite the value a bare return (or an explicit return of
//     a variable, or of any expression that reads the named result) would return, and
//     the tracked value predates the closure, so those return paths must not be
//     treated as always-safe either.
type namedResultMutations struct {
	afterReturn map[int]bool
	synchronous map[int]bool
	// byObject maps each named result object to its result index, so return
	// expressions can be checked for reads of a mutated named result by
	// object identity rather than by name.
	byObject map[types.Object]int
}

// closureContext describes when the code being visited can run relative to the
// enclosing function's return values being set.
type closureContext int

const (
	// outsideClosure is the enclosing function's own flow: assignments to named
	// results here are the values the return tracking already follows.
	outsideClosure closureContext = iota
	// inSynchronousClosure is a closure invoked immediately from code that itself
	// runs before the return values are set, so it completes before execution
	// continues in the enclosing function.
	inSynchronousClosure
	// inEscapingClosure is a closure that may run after the return values are set.
	inEscapingClosure
)

type namedResultMutatedVisitor struct {
	rootNode  *RootAssertionNode
	byObject  map[types.Object]int
	mutations *namedResultMutations
	context   closureContext
}

func (v namedResultMutatedVisitor) Visit(node ast.Node) ast.Visitor {
	switch node := node.(type) {
	case *ast.CallExpr:
		if lit := funcLitOf(node.Fun); lit != nil {
			// A closure invoked immediately completes before execution continues,
			// unless the invoking code itself may run after the return values are
			// set. Its arguments are evaluated in the current context.
			bodyContext := v.context
			if bodyContext == outsideClosure {
				bodyContext = inSynchronousClosure
			}
			v.walkFuncLit(lit, bodyContext)
			for _, arg := range node.Args {
				ast.Walk(v, arg)
			}
			return nil
		}
	case *ast.DeferStmt:
		// A deferred closure runs when the enclosing function returns: after the
		// return values are set for a defer in the function's own flow, but before
		// execution continues in the enclosing function for a defer inside a
		// synchronous closure.
		if lit := funcLitOf(node.Call.Fun); lit != nil {
			bodyContext := inEscapingClosure
			if v.context == inSynchronousClosure {
				bodyContext = inSynchronousClosure
			}
			v.walkFuncLit(lit, bodyContext)
			for _, arg := range node.Call.Args {
				ast.Walk(v, arg)
			}
			return nil
		}
	case *ast.GoStmt:
		// A closure launched with go can run at any later time, including after
		// the return values are set.
		if lit := funcLitOf(node.Call.Fun); lit != nil {
			v.walkFuncLit(lit, inEscapingClosure)
			for _, arg := range node.Call.Args {
				ast.Walk(v, arg)
			}
			return nil
		}
	case *ast.FuncLit:
		// A closure that is not invoked immediately where it appears (stored,
		// passed as an argument, returned, ...) may run after the return values
		// are set.
		v.walkFuncLit(node, inEscapingClosure)
		return nil
	case *ast.AssignStmt:
		if v.context != outsideClosure {
			for _, lhs := range node.Lhs {
				v.markIfNamedResult(lhs)
			}
		}
	case *ast.RangeStmt:
		if v.context != outsideClosure && node.Tok == token.ASSIGN {
			v.markIfNamedResult(node.Key)
			v.markIfNamedResult(node.Value)
		}
	case *ast.UnaryExpr:
		if node.Op == token.AND {
			// Any holder of the address can overwrite the named result after the
			// return values are set, wherever the address is taken.
			v.markAfterReturn(node.X)
		}
	}
	return v
}

// walkFuncLit visits a function literal's body in the given context. The type
// expression is visited in the current context.
func (v namedResultMutatedVisitor) walkFuncLit(lit *ast.FuncLit, bodyContext closureContext) {
	ast.Walk(v, lit.Type)
	bodyVisitor := v
	bodyVisitor.context = bodyContext
	ast.Walk(bodyVisitor, lit.Body)
}

// funcLitOf returns the function literal an expression denotes, unwrapping
// parentheses, or nil if the expression is not a function literal.
func funcLitOf(expr ast.Expr) *ast.FuncLit {
	lit, _ := ast.Unparen(expr).(*ast.FuncLit)
	return lit
}

func (v namedResultMutatedVisitor) markIfNamedResult(expr ast.Expr) {
	index, ok := v.namedResultIndex(expr)
	if !ok {
		return
	}
	if v.context == inSynchronousClosure {
		v.mutations.synchronous[index] = true
	} else {
		v.mutations.afterReturn[index] = true
	}
}

func (v namedResultMutatedVisitor) markAfterReturn(expr ast.Expr) {
	if index, ok := v.namedResultIndex(expr); ok {
		v.mutations.afterReturn[index] = true
	}
}

func (v namedResultMutatedVisitor) namedResultIndex(expr ast.Expr) (int, bool) {
	// Assignment targets and address operands may be parenthesized, as in
	// (result) = nil or &(result).
	ident, ok := ast.Unparen(expr).(*ast.Ident)
	if !ok {
		return 0, false
	}
	index, ok := v.byObject[v.rootNode.ObjectOf(ident)]
	return index, ok
}

// namedResultMutationsOf returns the named-result mutations of the enclosing
// function (see namedResultMutations). It returns empty maps for functions
// without named results.
func namedResultMutationsOf(rootNode *RootAssertionNode) namedResultMutations {
	mutations := namedResultMutations{
		afterReturn: make(map[int]bool),
		synchronous: make(map[int]bool),
	}
	decl := rootNode.FuncDecl()
	if decl == nil || decl.Body == nil || decl.Type.Results == nil {
		return mutations
	}
	byObject := make(map[types.Object]int)
	index := 0
	for _, field := range decl.Type.Results.List {
		if len(field.Names) == 0 {
			index++
			continue
		}
		for _, name := range field.Names {
			if name.Name != "_" {
				if obj := rootNode.ObjectOf(name); obj != nil {
					byObject[obj] = index
				}
			}
			index++
		}
	}
	if len(byObject) == 0 {
		return mutations
	}
	mutations.byObject = byObject
	visitor := namedResultMutatedVisitor{
		rootNode:  rootNode,
		byObject:  byObject,
		mutations: &mutations,
	}
	ast.Walk(visitor, decl.Body)
	return mutations
}

// returnsVariable reports whether a return expression is (possibly parenthesized)
// a variable, whose tracked value may predate a synchronous closure that assigned
// to a named result. A non-variable return expression is evaluated and assigned to
// the named result after such a closure completes, so the closure cannot overwrite
// the returned value, unless the expression itself reads a named result the closure
// may have overwritten (see readsSynchronouslyMutatedNamedResult).
func returnsVariable(expr ast.Expr) bool {
	_, ok := ast.Unparen(expr).(*ast.Ident)
	return ok
}

// readsSynchronouslyMutatedNamedResult reports whether a return expression reads
// any named result that a synchronous closure may have overwritten, as in
// return (*Result)(result), err after func() { result = nil }(). The conversion
// is otherwise tracked as never-nil, even though it returns the nil value the
// closure assigned. Identifiers are resolved by object identity, so a shadowed
// variable with the same name does not count, and an independent fresh
// allocation such as return (*Result)(&Result{}), err is not blocked.
func readsSynchronouslyMutatedNamedResult(rootNode *RootAssertionNode, mutations namedResultMutations, expr ast.Expr) bool {
	if len(mutations.synchronous) == 0 {
		return false
	}
	reads := false
	ast.Inspect(expr, func(node ast.Node) bool {
		ident, ok := node.(*ast.Ident)
		if !ok {
			return true
		}
		if index, ok := mutations.byObject[rootNode.ObjectOf(ident)]; ok && mutations.synchronous[index] {
			reads = true
			return false
		}
		return true
	})
	return reads
}

// createReturnConsumersForAlwaysSafe creates return consumers for the non-return expressions in the return statement
// for tracking potential "always safe" cases
func createReturnConsumersForAlwaysSafe(rootNode *RootAssertionNode, nonErrResults []ast.Expr, retStmt *ast.ReturnStmt, isNamedReturn bool) {
	mutations := namedResultMutationsOf(rootNode)
	for i := range nonErrResults {
		if asthelper.IsEmptyExpr(nonErrResults[i]) {
			// A blank named result on a bare return is never assigned, so the caller
			// receives the zero value (nil for a nilable result). Record that path as
			// potentially nil instead of leaving it untracked, which would let the
			// other return paths alone decide the always-safe conclusion.
			if !typeshelper.TypeBarsNilness(rootNode.FuncObj().Signature().Results().At(i).Type()) {
				addAlwaysSafeBlockingTrigger(rootNode, nonErrResults[i], i, retStmt, isNamedReturn,
					&annotation.BlankVarReturn{ProduceTriggerTautology: &annotation.ProduceTriggerTautology{}})
			}
			continue
		}
		if mutations.afterReturn[i] || (mutations.synchronous[i] && returnsVariable(nonErrResults[i])) ||
			readsSynchronouslyMutatedNamedResult(rootNode, mutations, nonErrResults[i]) {
			// Code that may run after the return values are set (or a holder of the
			// result's address) can overwrite this named result, so the value tracked
			// here is only the pre-defer value and cannot support an always-safe
			// conclusion. The same holds for a synchronous closure that assigns to
			// a named result when this path returns a variable, or any expression
			// that reads a named result the closure may have overwritten (for
			// example a conversion of it): the closure may have overwritten the
			// value the tracking follows. A synchronous closure does not block an
			// independent non-variable return expression, which is evaluated and
			// assigned to the named result after the closure completes.
			if !typeshelper.TypeBarsNilness(rootNode.FuncObj().Signature().Results().At(i).Type()) {
				addAlwaysSafeBlockingTrigger(rootNode, nonErrResults[i], i, retStmt, isNamedReturn,
					&annotation.ProduceTriggerTautology{})
			}
			continue
		}

		rootNode.AddConsumption(&annotation.ConsumeTrigger{
			Annotation: &annotation.UseAsReturn{
				TriggerIfNonNil: &annotation.TriggerIfNonNil{
					Ann: &annotation.RetAnnotationKey{
						FuncDecl: rootNode.FuncObj(),
						RetNum:   i,
					},
				},
				IsNamedReturn:        isNamedReturn,
				IsTrackingAlwaysSafe: true,
				RetStmt:              retStmt},
			Expr:   nonErrResults[i],
			Guards: guard.NoGuards(),
		})
	}
}

// createSpecialConsumersForAllReturns conservatively creates specially designed consumers for all return expressions, error and non-error
func createSpecialConsumersForAllReturns(rootNode *RootAssertionNode, nonErrRetExpr []ast.Expr, errRetExpr ast.Expr, errRetIndex int, retStmt *ast.ReturnStmt, isNamedReturn bool) {
	for i := range nonErrRetExpr {
		// don't do anything if the expression is a blank identifier ("_")
		if asthelper.IsEmptyExpr(nonErrRetExpr[i]) {
			continue
		}
		consumer := &annotation.ConsumeTrigger{
			Annotation: &annotation.UseAsNonErrorRetDependentOnErrorRetNilability{
				TriggerIfNonNil: &annotation.TriggerIfNonNil{Ann: annotation.RetKeyFromRetNum(rootNode.FuncObj(), i)},
				RetStmt:         retStmt,
				IsNamedReturn:   isNamedReturn,
			},
			Expr:   nonErrRetExpr[i],
			Guards: guard.NoGuards(),
		}
		rootNode.AddConsumption(consumer)
	}

	rootNode.AddConsumption(&annotation.ConsumeTrigger{
		Annotation: &annotation.UseAsErrorRetWithNilabilityUnknown{
			TriggerIfNonNil: &annotation.TriggerIfNonNil{Ann: annotation.RetKeyFromRetNum(rootNode.FuncObj(), errRetIndex)},
			RetStmt:         retStmt,
			IsNamedReturn:   isNamedReturn,
		},
		Expr:   errRetExpr,
		Guards: guard.NoGuards(),
	})
}

func typeIsString(t types.Type) bool {
	if t, ok := t.(*types.Basic); ok && t.Kind() == types.String {
		return true
	}
	return false
}

// some expressions consume their subexpressions specifically when assigned to - for now, we are
// aware only of map indices written to as having this behavior
// exprAsConsumedByAssignment recognizes these cases, and returns the corresponding consumeTrigger
// if one is found, otherwise returning `nil, false`
// nilable(result 0)
func exprAsConsumedByAssignment(rootNode *RootAssertionNode, expr ast.Node) *annotation.ConsumeTrigger {
	if exprType, ok := expr.(*ast.IndexExpr); ok {
		t := rootNode.Pass().TypesInfo.TypeOf(exprType.X)
		if typeshelper.IsDeeplyType[*types.Map](t) {
			return &annotation.ConsumeTrigger{
				Annotation: &annotation.MapWrittenTo{ConsumeTriggerTautology: &annotation.ConsumeTriggerTautology{}},
				Expr:       exprType.X,
				Guards:     guard.NoGuards(),
			}
		}
	}
	return nil
}

// exprAsAssignmentConsumer is similar to parseExprAsProducer, but tries to parse the passed
// expression as a _consumer_ instead of as a _producer_. The simplest illustrative example of
// this is when a field read expression is passed as `expr` - meaning a field is being assigned
// to - such as `x.f = y`. This will result in an `annotation.FldAssign` being returned, which
// will serve to produce an error if that field is non-nil and a nilable value flows into it
// through the assignment triggering this call to exprAsAssignmentConsumer.
// other notable cases include passing a send expression here (which is why we take an `ast.Node`
// not `ast.Expr`, and various "deep" assignments such as to an index of an object
// nilable(result 0)
func exprAsAssignmentConsumer(rootNode *RootAssertionNode, expr ast.Node, exprRHS ast.Node) (annotation.ConsumingAnnotationTrigger, error) {
	if expr, ok := expr.(ast.Expr); ok && asthelper.IsEmptyExpr(expr) {
		return nil, nil
	}

	handleAssignmentToIdent := func(ident *ast.Ident) annotation.ConsumingAnnotationTrigger {
		v := rootNode.ObjectOf(ident).(*types.Var)
		if annotation.VarIsGlobal(v) {
			// we've found an assignment to a global
			return &annotation.GlobalVarAssign{
				TriggerIfNonNil: &annotation.TriggerIfNonNil{
					Ann: &annotation.GlobalVarAnnotationKey{
						VarDecl: v,
					}}}
		}
		return nil
	}

	handleDeepAssignmentToIdent :=
		func(ident *ast.Ident) annotation.ConsumingAnnotationTrigger {
			funcObj := rootNode.FuncObj()
			varObj := rootNode.ObjectOf(ident).(*types.Var)
			if typeshelper.IsDeep(varObj.Type()) {
				if annotation.VarIsParam(funcObj, varObj) {
					// we've found an assignment to a parameter with deep type - have to check its deep annotation!
					paramKey := annotation.ParamKeyFromName(funcObj, varObj)

					// but first - if it's a variadic parameter then its "deep" annotation is really just
					// its shallow annotation:
					if annotation.VarIsVariadicParam(funcObj, varObj) {
						return &annotation.VariadicParamAssignDeep{
							TriggerIfNonNil: &annotation.TriggerIfNonNil{
								Ann: paramKey}}
					}

					// we've concluded it's not a variadic parameter
					return &annotation.ParamAssignDeep{
						TriggerIfDeepNonNil: &annotation.TriggerIfDeepNonNil{
							Ann: paramKey}}
				}
				if annotation.VarIsGlobal(varObj) {
					// we've found an assignment to a global var with deep type - have to check its deep annotation!
					return &annotation.GlobalVarAssignDeep{
						TriggerIfDeepNonNil: &annotation.TriggerIfDeepNonNil{
							Ann: &annotation.GlobalVarAnnotationKey{
								VarDecl: varObj,
							}}}
				}
			}
			return nil
		}

	handleDeepAssignmentToExpr :=
		func(expr ast.Expr) (annotation.ConsumingAnnotationTrigger, error) {

			switch expr := expr.(type) {
			case *ast.Ident:
				if consumer := handleDeepAssignmentToIdent(expr); consumer != nil {
					return consumer, nil
				}
			case *ast.SelectorExpr:
				if rootNode.isPkgName(expr.X) {
					if consumer := handleDeepAssignmentToIdent(expr.Sel); consumer != nil {
						return consumer, nil
					}
				}

				// this is an assignment to an index of a field
				fldObj := rootNode.ObjectOf(expr.Sel).(*types.Var)
				if fldObj.IsField() && typeshelper.IsDeep(fldObj.Type()) {
					return &annotation.FieldAssignDeep{
						TriggerIfDeepNonNil: &annotation.TriggerIfDeepNonNil{
							Ann: &annotation.FieldAnnotationKey{FieldDecl: fldObj},
						},
					}, nil
				}
			case *ast.CallExpr:
				// check if this is a call to a function by name; any other callee (a variable of
				// function type, a builtin such as make, or a conversion to a named type) falls
				// through to the handling by type below, as a call of a function literal does
				if ident := asthelper.FuncIdentFromCallExpr(expr); ident != nil {
					obj, ok := rootNode.ObjectOf(ident).(*types.Func)
					if !ok {
						break
					}
					if obj.Type().(*types.Signature).Results().Len() != 1 {
						return nil, errors.New("multiply returning function treated as assignment consumer")
					}
					return &annotation.FuncRetAssignDeep{
						TriggerIfDeepNonNil: &annotation.TriggerIfDeepNonNil{
							Ann: annotation.RetKeyFromRetNum(obj, 0),
						},
					}, nil
				}
			case *ast.IndexExpr:
				return exprAsAssignmentConsumer(rootNode, expr.X, exprRHS)
			}

			nameAsDeepTrigger := func(name *types.TypeName) *annotation.TriggerIfDeepNonNil {
				return &annotation.TriggerIfDeepNonNil{Ann: &annotation.TypeNameAnnotationKey{TypeDecl: name}}
			}

			exprType := rootNode.Pass().TypesInfo.Types[expr].Type

			if named, ok := exprType.(*types.Named); ok {
				// Calling Underlying on [types.Named] will always return the unnamed type, so we
				// do not have to recursively "unwrap" the [types.Named].
				// See [https://github.com/golang/example/tree/master/gotypes#named-types].
				switch named.Underlying().(type) {
				case *types.Slice:
					return &annotation.SliceAssign{TriggerIfDeepNonNil: nameAsDeepTrigger(named.Obj())}, nil
				case *types.Array:
					return &annotation.ArrayAssign{TriggerIfDeepNonNil: nameAsDeepTrigger(named.Obj())}, nil
				case *types.Map:
					return &annotation.MapAssign{TriggerIfDeepNonNil: nameAsDeepTrigger(named.Obj())}, nil
				case *types.Pointer:
					return &annotation.PtrAssign{TriggerIfDeepNonNil: nameAsDeepTrigger(named.Obj())}, nil
				case *types.Chan:
					return &annotation.ChanSend{TriggerIfDeepNonNil: nameAsDeepTrigger(named.Obj())}, nil
				}
			}

			// at this point - the value being deeply assigned to is of deep type but is not linked
			// to an annotation site, for example, local variables.
			// so we introspect on its type alone

			if !annotation.TypeIsDeepDefaultNilable(exprType) {
				if ident, ok := expr.(*ast.Ident); ok {
					varObj := rootNode.ObjectOf(ident).(*types.Var)
					return &annotation.LocalVarAssignDeep{
						TriggerIfDeepNonNil: &annotation.TriggerIfDeepNonNil{
							Ann: &annotation.LocalVarAnnotationKey{
								VarDecl: varObj,
							},
						},
					}, nil
				}
				return &annotation.DeepAssignPrimitive{ConsumeTriggerTautology: &annotation.ConsumeTriggerTautology{}}, nil
			}
			return nil, nil
		}

	switch expr := expr.(type) {
	case *ast.Ident:
		// This block checks if the rhs of the assignment is the builtin append function for slices.
		varObj := rootNode.ObjectOf(expr).(*types.Var)
		if call, ok := exprRHS.(*ast.CallExpr); ok && typeshelper.IsDeeplyType[*types.Slice](varObj.Type()) {
			if fun, ok := call.Fun.(*ast.Ident); ok && rootNode.ObjectOf(fun) == typeshelper.BuiltinAppend {
				if annotation.VarIsParam(rootNode.FuncObj(), varObj) {
					// If there is a deep assignment to a slice using append method
					return handleDeepAssignmentToExpr(expr)
				}
			}
		}
		if consumer := handleAssignmentToIdent(expr); consumer != nil {
			return consumer, nil
		}

	case *ast.SelectorExpr:
		if rootNode.isPkgName(expr.X) {
			if consumer := handleAssignmentToIdent(expr.Sel); consumer != nil {
				return consumer, nil
			}
		}

		if rootNode.functionContext.functionConfig.EnableStructInitCheck {
			if head := asthelper.GetSelectorExprHeadIdent(expr); head != nil {
				if obj, ok := rootNode.ObjectOf(head).(*types.Var); ok {
					if !annotation.VarIsGlobal(obj) {
						// If field access for a variable that is not a global var we rely on default field nilability based on
						// escape analysis, and thus we do not create any triggers for field assignments.
						// For global variables we still maintain the previous behaviour. Thus do not return anything.
						// For a global variable g, `g.f = nil` would result in a const nil field assignment trigger.
						// However, for other type of variables `p.f = nil` would result into an escape trigger only if the
						// field escapes as per the definition of field escape in our analysis.
						return nil, nil
					}
				}
			}
		}

		return &annotation.FldAssign{
			TriggerIfNonNil: &annotation.TriggerIfNonNil{
				Ann: &annotation.FieldAnnotationKey{
					FieldDecl: rootNode.ObjectOf(expr.Sel).(*types.Var),
				},
			},
		}, nil
	case *ast.StarExpr:
		return handleDeepAssignmentToExpr(expr.X)
	case *ast.IndexExpr:
		return handleDeepAssignmentToExpr(expr.X)
	case *ast.SendStmt:
		return handleDeepAssignmentToExpr(expr.Chan)
	}

	// no recognized source of deep nilability consumption
	return nil, nil
}

func composeRootFuncs(f1, f2 RootFunc) RootFunc {
	return func(node *RootAssertionNode) {
		f1(node)
		f2(node)
	}
}

// This takes a cfg, and generates the information we need from it:
//  1. its set of blocks, with a synthetic exit block appended to start backpropagation
//  2. for conditional branching blocks, add "pre-processing" to insert nil-checks corresponding to
//     their branch condition. If blocks[i] is a conditional, then preprocessing[i].trueBranchFunc will
//     be a function to insert the true result of the check and preprocessing[i].falseBranchFunc will
//     be a function to insert the false result
//
// The `richCheckBlocks` that it takes represents, for each block, which richCheckEffects hold at
// the end of that block
//
// postcondition - length of two return slices is equal
func blocksAndPreprocessingFromCFG(functionContext FunctionContext, graph *cfg.CFG, richCheckBlocks [][]RichCheckEffect) (
	[]*cfg.Block, []*preprocessPair) {
	pass := functionContext.pass

	// Start backpropagation at returns, no-return calls and self-loops.
	exit := &cfg.Block{Index: int32(len(graph.Blocks)), Live: true}
	for _, block := range graph.Blocks {
		if !block.Live {
			continue
		}
		succ := block.Succs
		if len(succ) == 0 || (len(succ) == 1 && succ[0] == block) {
			block.Succs = append(succ, exit)
		}
	}
	blocks := append(graph.Blocks, exit)

	// generate pre-processing
	preprocessing := make([]*preprocessPair, len(blocks))

	for i := range richCheckBlocks {
		if cond := getConditional(blocks[i]); cond != nil {
			// blocks[i] is a conditional

			// so add nil check productions to each successor
			// this is where the assumption that True Name = Succs[0], False Name = Succs[1] shows up
			trueNilCheck, falseNilCheck, isNoop := AddNilCheck(pass, cond)
			if !isNoop {
				// we've discovered that this is a nil check
				preprocessing[i] = &preprocessPair{
					trueBranchFunc:  trueNilCheck,
					falseBranchFunc: falseNilCheck,
				}
			}

			// prune consumers behind contradictory nil checks on stable variables (see nilAssumptions).
			// AddNilCheck already produced a pair for every comparison edgeFuncs accepts, so compose
			// onto it.
			if onNil, onNonNil, ok := functionContext.nilAssumptions.edgeFuncs(pass, cond); ok {
				preprocessing[i].trueBranchFunc = composeRootFuncs(preprocessing[i].trueBranchFunc, onNil)
				preprocessing[i].falseBranchFunc = composeRootFuncs(onNonNil, preprocessing[i].falseBranchFunc)
			}

			// now check for RichCheckEffects triggered by this conditional
			for _, effect := range richCheckBlocks[i] {
				trueCheck, falseCheck, triggered := effect.effectIfTrue, effect.effectIfFalse, effect.isTriggeredBy(cond)
				if lenEffect, ok := effect.(*LenLocalVar); ok {
					// The effect of a LenLocalVar depends on the conditional itself.
					var isNoop bool
					trueCheck, falseCheck, isNoop = lenEffect.nilChecksFor(cond)
					triggered = !isNoop
				}
				if triggered {
					if preprocessing[i] == nil {
						preprocessing[i] = &preprocessPair{
							trueBranchFunc:  trueCheck,
							falseBranchFunc: falseCheck,
						}
					} else {
						preprocessing[i].trueBranchFunc = composeRootFuncs(
							preprocessing[i].trueBranchFunc, trueCheck)
						preprocessing[i].falseBranchFunc = composeRootFuncs(
							preprocessing[i].falseBranchFunc, falseCheck)
					}
				}
			}
		} else if rangeExpr := getRangeExpr(blocks[i]); rangeExpr != nil {
			blockSuccs := blocks[i].Succs

			// blocks[i] is a precursor to a range loop
			if blockSuccs == nil || len(blocks[i].Succs) != 1 {
				panic("expected shape of CFG violated: block that ends with range has " +
					"non-singular successors")
			}

			// this is the actual range loop node with two successors
			rangeLoop := blockSuccs[0]
			if len(rangeLoop.Nodes) != 0 {
				panic("expected shape of CFG violated: block presumed to be a range loop has " +
					"a nonzero number of nodes")
			}
			if len(rangeLoop.Succs) != 2 {
				panic("expected shape of CFG violated: block presumed to be a range loop has " +
					"a number of successors other than 2")
			}

			preprocessing[rangeLoop.Index] =
				&preprocessPair{
					trueBranchFunc: func(node *RootAssertionNode) { // producing ranging expression as nonnil
						node.AddProduction(&annotation.ProduceTrigger{
							Annotation: &annotation.RangeOver{ProduceTriggerNever: &annotation.ProduceTriggerNever{}},
							Expr:       rangeExpr,
						})
					},
					falseBranchFunc: func(*RootAssertionNode) {}, // no-op
				}
		}
	}

	return blocks, preprocessing
}

// nonnil(idents, result 0)
func toExprSlice(idents []*ast.Ident) []ast.Expr {
	exprs := make([]ast.Expr, len(idents))
	for i := range idents {
		exprs[i] = idents[i]
	}
	return exprs
}

func exprAsDeepProducer(rootNode *RootAssertionNode, expr ast.Expr) annotation.ProducingAnnotationTrigger {
	_, parsedExpr := rootNode.ParseExprAsProducer(expr, true)
	if len(parsedExpr) > 1 {
		panic("multiply returning function passed where a deep producer is expected - tuple types are not deep")
	}
	if len(parsedExpr) == 0 || !parsedExpr[0].IsDeep() || parsedExpr[0].GetDeep() == nil {
		// the expr is not deeply nilable
		return &annotation.ProduceTriggerNever{}
	}
	return parsedExpr[0].GetDeep().Annotation
}

// CheckGuardOnFullTrigger gives guarding its intended semantics:
// if a full trigger would be created with a guarded producer but
// not a guarded consumer, then the production as written in the
// trigger is ignored and replaced with an always-nilable-producing
// instance of annotation.GuardMissing
func CheckGuardOnFullTrigger(trigger annotation.FullTrigger) annotation.FullTrigger {
	if trigger.Producer.Annotation.NeedsGuardMatch() && trigger.Consumer.Annotation.NeedsGuard() && !trigger.Consumer.GuardMatched {
		return annotation.FullTrigger{
			Producer: &annotation.ProduceTrigger{
				Annotation: &annotation.GuardMissing{
					ProduceTriggerTautology: &annotation.ProduceTriggerTautology{},
					OldAnnotation:           trigger.Producer.Annotation,
				},
				Expr: trigger.Producer.Expr,
			},
			Consumer: trigger.Consumer,
		}
	}
	return trigger
}

// addAssignmentToConsumer updates the consumer with assignment entries for informative printing of errors
func addAssignmentToConsumer(lhs, rhs ast.Expr, pass *analysishelper.EnhancedPass, consumer annotation.ConsumingAnnotationTrigger) error {
	var lhsExprStr, rhsExprStr string
	var err error

	if lhsExprStr, err = asthelper.PrintExpr(lhs, pass.Fset, true /* isShortenExpr */); err != nil {
		return fmt.Errorf("converting LHS of assignment to string: %w", err)
	}
	if rhsExprStr, err = asthelper.PrintExpr(rhs, pass.Fset, true /* isShortenExpr */); err != nil {
		return fmt.Errorf("converting RHS of assignment to string: %w", err)
	}

	consumer.AddAssignment(annotation.Assignment{
		LHSExprStr: lhsExprStr,
		RHSExprStr: rhsExprStr,
		Position:   pass.PosToLocation(lhs.Pos()),
	})

	return nil
}

func addReturnConsumers(rootNode *RootAssertionNode, node *ast.ReturnStmt, expr ast.Expr, retKey *annotation.RetAnnotationKey, isNamedReturn bool) {
	// add shallow consumer
	rootNode.AddConsumption(&annotation.ConsumeTrigger{
		Annotation: &annotation.UseAsReturn{
			TriggerIfNonNil: &annotation.TriggerIfNonNil{
				Ann: retKey},
			IsNamedReturn: isNamedReturn,
			RetStmt:       node},
		Expr:   expr,
		Guards: guard.NoGuards(),
	})

	// If expr is a deep type, then we track its deep nilability as well.
	// ```
	// E.g., func foo(s []*int) []*int {
	//   s[0] = nil
	//   return s  // <-- track shallow and deep nilability of `s` here
	// }
	// ```
	if typeshelper.IsDeep(rootNode.Pass().TypesInfo.TypeOf(expr)) {
		producer := &annotation.ProduceTrigger{
			Annotation: exprAsDeepProducer(rootNode, expr),
			Expr:       expr,
		}
		consumer := &annotation.ConsumeTrigger{
			Annotation: &annotation.UseAsReturnDeep{
				TriggerIfDeepNonNil: &annotation.TriggerIfDeepNonNil{
					Ann: retKey},
				IsNamedReturn: isNamedReturn,
				RetStmt:       node},
			Expr:   expr,
			Guards: guard.NoGuards(),
		}
		// since this is an implicit tracking of the deep nilability of expr, we don't need to
		// check for its guarding.
		consumer.Annotation.SetNeedsGuard(false)

		// We add a full trigger here directly because if we add only a deep consumer here, then it gets added
		// to the same assertion node in the assertion tree as for the shallow consumer above. This is a problem
		// since a producer actually meant for the shallow consumer also incorrectly matches the deep consumer.
		rootNode.AddNewTriggers(annotation.FullTrigger{
			Producer: producer,
			Consumer: consumer,
		})
	}
}
