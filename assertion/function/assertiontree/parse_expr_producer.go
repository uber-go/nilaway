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
	"go/ast"
	"go/token"
	"go/types"

	"go.uber.org/nilaway/annotation"
	"go.uber.org/nilaway/assertion/function/producer"
	"go.uber.org/nilaway/hook"
	"go.uber.org/nilaway/util/asthelper"
	"go.uber.org/nilaway/util/typeshelper"
)

// ParseExprAsProducer takes an expression, and determines whether it is `trackable` - i.e. if it is a
// linear sequence of variable reads, field reads, indexes by `stable` expressions, and function calls
// with `stable` arguments. An expression is `stable` if our static analysis assume that multiple
// syntactic occurrences of it will always yield the same value - i.e. they are assumed to be constant.
//
// This function and the cases in which it returns a sequence of nodes serve as our internal
// definition of `trackable`, and similarly the function isStable below serves as our internal
// definition of `stable`.
//
// # Of its two return values, shallowSeq and producer, only one will be non-nil
//
// In the case that expr is trackable, shallowSeq will be non-nil, and contain the AssertionNodes
// without pointers between them that characterize the give expression.
//
// In the case that expr is not trackable, shallowSeq will be nil. If expr is known to be non-nil
// (e.g. a non-nil constant) then producer will be nil too, but otherwise it will be a slice of
// produceTriggers encapsulating the conditions under which expr could be nil. The slice will have
// length 1 for every expr except multiply returning functions, for which it will have length equal
// to the number of returns of that function.
//
// The function also takes a flag doNotTrack which, if set to true, always treats the expr
// as non-trackable and gives its producer trigger or nil if it's not a nilable expression.
//
// ParseExprAsProducer will panic if passed the empty expression `_`
//
// nilable(shallowSeq)
// nilable(producers)
//
// TODO: split this up into smaller functions with more granular documentation
func (r *RootAssertionNode) ParseExprAsProducer(expr ast.Expr, doNotTrack bool) (
	shallowSeq TrackableExpr, producers []producer.ParsedProducer) {

	parseIdent := func(expr *ast.Ident) (TrackableExpr, []producer.ParsedProducer) {
		if asthelper.IsEmptyExpr(expr) {
			r.Pass().Panic("the empty identifier is not an expression - don't pass it to ParseExprAsProducer", expr.Pos())
		}
		if r.isNil(expr) {
			return nil, []producer.ParsedProducer{producer.ShallowParsedProducer{
				Producer: &annotation.ProduceTrigger{
					Annotation: &annotation.ConstNil{ProduceTriggerTautology: &annotation.ProduceTriggerTautology{}},
					Expr:       expr,
				},
			}}
		}
		if r.isConst(expr) || r.isBuiltIn(expr) || r.isStable(expr) || r.isTypeName(expr) || r.isFunc(expr) {
			// we assume none of these types of identifiers return nil
			// TODO: refine this handling of constants
			return nil, nil
		}

		funcObj := r.FuncObj()
		varObj := r.ObjectOf(expr).(*types.Var)
		if doNotTrack {
			if annotation.VarIsRecv(funcObj, varObj) {
				return nil, []producer.ParsedProducer{producer.DeepParsedProducer{
					ShallowProducer: &annotation.ProduceTrigger{
						Annotation: &annotation.MethodRecv{
							TriggerIfNilable: &annotation.TriggerIfNilable{
								Ann: &annotation.RecvAnnotationKey{FuncDecl: funcObj}},
							VarDecl: varObj,
						},
						Expr: expr,
					},
					DeepProducer: &annotation.ProduceTrigger{
						Annotation: annotation.DeepNilabilityOfVar(funcObj, varObj),
						Expr:       expr,
					},
				}}
			}
			varProducer := func() *annotation.ProduceTrigger {
				if annotation.VarIsParam(funcObj, varObj) {
					return &annotation.ProduceTrigger{
						Annotation: annotation.ParamAsProducer(funcObj, varObj),
						Expr:       expr,
					}
				}
				if annotation.VarIsGlobal(varObj) {
					return &annotation.ProduceTrigger{
						Annotation: &annotation.GlobalVarRead{
							TriggerIfNilable: &annotation.TriggerIfNilable{
								Ann: &annotation.GlobalVarAnnotationKey{
									VarDecl: varObj,
								}}},
						Expr: expr,
					}
				}
				// in the case of a totally unrecognized identifier - we assume nilability
				return &annotation.ProduceTrigger{
					Annotation: &annotation.ProduceTriggerTautology{},
					Expr:       expr,
				}
			}
			return nil, []producer.ParsedProducer{producer.DeepParsedProducer{
				ShallowProducer: varProducer(),
				DeepProducer: &annotation.ProduceTrigger{
					Annotation: annotation.DeepNilabilityOfVar(funcObj, varObj),
					Expr:       expr,
				},
			}}
		}
		if r.isPkgName(expr) {
			panic("ParseExprAsProducer should not be called on bare package names")
		}

		// by process of elimination, it's a variable, so track it!
		return TrackableExpr{&varAssertionNode{decl: r.ObjectOf(expr).(*types.Var)}}, nil
	}

	// this function represents the case in which we have identified that the value of the
	// expression being parsed flows from a _deep read_ to the expression `deepExpr`.
	// this function is only to be used in cases when we have determined that the parsed
	// expression is not trackable.
	parseDeepRead := func(
		recv TrackableExpr, // the already parsed prefix to `expr` - all we care about is whether nil
		deepExpr ast.Expr, // the expression we identified is being deeply read for this parse
		expr ast.Expr, // the overall expression being parsed - used to construct `annotation.ProduceTrigger`s
		rproducers []producer.ParsedProducer, // the, possibly already set, parse of `deepExpr`
		// in general - our goal is to obtain the parse of `deepExpr` - then lift its deep producer to
		// the shallow producer of a new `ParsedProducer`, and populate the new deep producer by a default
		// based on type name if applicable
	) []producer.ParsedProducer {

		if recv != nil {
			// this is so that if the first time we parsed this we determined it was trackable,
			// then re re-parse to obtain as a non-tracked producer
			// an example case is that the receiver was trackable in an index expression,
			// but the index was non-literal
			_, rproducers = r.ParseExprAsProducer(deepExpr, true)
		}

		if len(rproducers) > 1 {
			panic("this should only be reachable if a multiply returning function is " +
				"passed to a deep read such as an index - a case that should result in a type error")
		}

		// Only deep producers have a deep trigger, so deep is non-nil exactly when
		// rproducers[0].IsDeep() holds. Checking deep itself lets the NilAway self-check see that it
		// is not nil below.
		var deep *annotation.ProduceTrigger
		if len(rproducers) > 0 {
			deep = rproducers[0].GetDeep()
		}
		if deep != nil {
			return []producer.ParsedProducer{producer.DeepParsedProducer{
				ShallowProducer: &annotation.ProduceTrigger{
					Annotation: deep.Annotation,
					Expr:       expr,
				},
				// there is no possible source for a doubly deep nilability annotation except
				// the named type of the expression
				DeepProducer: &annotation.ProduceTrigger{
					Annotation: annotation.DeepNilabilityAsNamedType(r.Pass().TypesInfo.Types[expr].Type),
					Expr:       expr,
				},
			}}
		}

		// if we reach here - that should mean that expr.X is not deeply nilable, so we know this
		// read cannot produce nil
		return []producer.ParsedProducer{producer.ShallowParsedProducer{Producer: &annotation.ProduceTrigger{
			Annotation: &annotation.ProduceTriggerNever{},
			Expr:       expr,
		}}}
	}

	switch expr := expr.(type) {
	case *ast.Ident:
		return parseIdent(expr)
	case *ast.SelectorExpr:
		// Some well-known stdlib package-level variables (e.g., os.Stdout/Stderr/Stdin, os.Args) are
		// documented to be non-nil, but NilAway would otherwise infer them as nilable. Short-circuit
		// to a nonnil producer for those reads.
		if prod := hook.AssumeGlobalVarNonnil(r.Pass(), expr); prod != nil {
			return nil, []producer.ParsedProducer{producer.ShallowParsedProducer{Producer: prod}}
		}

		if r.isPkgName(expr.X) {
			// if we've reduced to a package-qualified identifier like pkg.A, just interpret it
			// as a bare identifier
			return parseIdent(expr.Sel)
		}

		if r.isBuiltIn(expr.Sel) || r.isFunc(expr.Sel) {
			// we assume builtins aren't nilable
			// functions are definitely not nilable
			return nil, nil
		}

		fldReadProduce := func() []producer.ParsedProducer {
			fldObj := r.ObjectOf(expr.Sel).(*types.Var)
			return []producer.ParsedProducer{producer.DeepParsedProducer{
				ShallowProducer: &annotation.ProduceTrigger{
					Annotation: &annotation.FldRead{
						TriggerIfNilable: &annotation.TriggerIfNilable{
							Ann: &annotation.FieldAnnotationKey{
								FieldDecl: fldObj}}},
					Expr: expr,
				},
				DeepProducer: &annotation.ProduceTrigger{
					Annotation: annotation.DeepNilabilityOfFld(fldObj),
					Expr:       expr,
				},
			}}
		}

		if doNotTrack {
			// treat as non-trackable
			return nil, fldReadProduce()
		}

		if recv, _ := r.ParseExprAsProducer(expr.X, false); recv != nil {
			// trackable access to a field
			return append(recv, &fldAssertionNode{decl: r.ObjectOf(expr.Sel).(*types.Var),
				functionContext: r.functionContext}), nil
		}
		// non-trackable access to a field - just return a produce trigger for that field
		return nil, fldReadProduce()

	case *ast.CallExpr:
		// we delay this check until we're sure we have to make it, as it could be expensive
		litArgs := func() bool {
			for _, expr := range expr.Args {
				if !r.isStable(expr) {
					return false
				}
			}
			return true
		}

		if prod := hook.AssumeReturn(r.Pass(), expr); prod != nil {
			return nil, []producer.ParsedProducer{producer.ShallowParsedProducer{Producer: prod}}
		}

		// the cases of a function and method call are different enough here that it would be useless
		// to try to subsume this switch with funcIdentFromCallExpr
		switch fun := expr.Fun.(type) {
		case *ast.Ident: // direct function call
			// Handle specially if the function is an anonymous function.
			if r.functionContext.functionConfig.EnableAnonymousFunc {
				fun = getFuncIdent(expr, &r.functionContext)
			} else {
				// TODO: this is a temporary fix to handle the case of anonymous functions.
				//  Remove this once we have have enabled the anonymous function support.
				funcLit := getFuncLitFromAssignment(fun)
				if funcLit != nil {
					sig := typeshelper.GetFuncSignature(r.Pass().TypesInfo.TypeOf(funcLit))
					if sig != nil && typeshelper.FuncIsErrReturning(sig) {
						return nil, []producer.ParsedProducer{producer.ShallowParsedProducer{Producer: &annotation.ProduceTrigger{
							Annotation: &annotation.TrustedFuncNonnil{ProduceTriggerNever: &annotation.ProduceTriggerNever{}},
							Expr:       expr,
						}}}
					}
				}
			}

			// Check if it is a type alias for a function type.
			// e.g., type MyFunc func() (*int, error)
			// func foo(f MyErrRetFunc) {
			// 		x, err := f()
			// 		if err != nil {
			// 			return
			// 		}
			// 		_ = *x
			// }
			// TODO: this is only a temporary fix to suppress false positives caused by type aliases.
			//  Remove this once we have implemented complete support for type aliases.
			t := r.Pass().TypesInfo.TypeOf(fun)
			if _, ok := t.(*types.Alias); ok {
				return nil, []producer.ParsedProducer{producer.ShallowParsedProducer{Producer: &annotation.ProduceTrigger{
					Annotation: &annotation.TrustedFuncNonnil{ProduceTriggerNever: &annotation.ProduceTriggerNever{}},
					Expr:       expr,
				}}}
			}

			// Check if the method is a function value, e.g., `f := func() {}` and then `f()`.
			// TODO: this is a temporary fix to suppress false positives caused by function values.
			//  Remove this once we have have implemented the function value support.
			if r.isVariable(fun) {
				if varObj, ok := r.ObjectOf(fun).(*types.Var); ok {
					if producers := r.getFuncValReturnProducers(varObj, expr); producers != nil {
						return nil, producers
					}
				}
				return nil, []producer.ParsedProducer{producer.ShallowParsedProducer{Producer: &annotation.ProduceTrigger{
					Annotation: &annotation.TrustedFuncNonnil{ProduceTriggerNever: &annotation.ProduceTriggerNever{}},
					Expr:       expr,
				}}}
			}

			if fun != nil && !r.isFunc(fun) {
				// The following block implements the basic support for append function where it has
				// only two arguments and the first argument is the same as the lhs of assignment.
				// Since in Go it is allowed to have only one argument in the append method, we need
				// to have a check to make sure that len(expr.Args) > 1
				if r.ObjectOf(fun) == typeshelper.BuiltinAppend && len(expr.Args) > 1 {
					// TODO: handle the correlation of return type of append with its first argument .
					// TODO: iterate over the arguments of the append call if it has more than two args
					rec, producers := r.ParseExprAsProducer(expr.Args[1], false)
					return rec, producers
				}

				// We are in the case of built-in functions. The below block particularly checks for the case of the
				// built-in `new` function for struct initialization handling. The `new` function returns a pointer to
				// the passed type (e.g., new(S) returns *S), which is same as creating a struct using composite
				// literal `&S{}`. We are interested in handling this case since all fields of the struct `S` would be
				// uninitialized with a `new(S)`.
				// TODO: below logic won't be required once we standardize the calls by replacing `new(S)` with `&S{}`
				//  in the preprocessing phase after  is implemented.
				if r.functionContext.functionConfig.EnableStructInitCheck && r.ObjectOf(fun) == typeshelper.BuiltinNew {
					rproducer := r.parseStructCreateExprAsProducer(expr.Args[0], nil)
					if rproducer != nil {
						return nil, []producer.ParsedProducer{rproducer}
					}
				}

				// for builtin funcs (e.g. new, make), we assume their return is never nil
				// similarly, we assume type casts (e.g. `int(x)`) never return nil
				// anonymous functions will also fall into this case
				return nil, nil
			}
			// non-builtin funcs
			if !doNotTrack && litArgs() {
				return TrackableExpr{&funcAssertionNode{
					decl: r.ObjectOf(fun).(*types.Func), args: expr.Args, call: expr}}, nil
			}
			// function call has non-literal args, so is not literal, use its return annotation
			// alternatively, doNotTrack was set
			return nil, r.getFuncReturnProducers(fun, expr)

		case *ast.SelectorExpr: // method call
			// Check if the selector is a function value, e.g., a struct field of function type
			// called as `s.f()`. Calls through function values whose signature follows the rich
			// check effect pattern (error-returning or ok-returning) get properly guarded
			// producers instead of being blanket-trusted.
			if r.isVariable(fun.Sel) {
				if varObj, ok := r.ObjectOf(fun.Sel).(*types.Var); ok {
					if producers := r.getFuncValReturnProducers(varObj, expr); producers != nil {
						return nil, producers
					}
				}
				return nil, []producer.ParsedProducer{producer.ShallowParsedProducer{Producer: &annotation.ProduceTrigger{
					Annotation: &annotation.TrustedFuncNonnil{ProduceTriggerNever: &annotation.ProduceTriggerNever{}},
					Expr:       expr,
				}}}
			}

			if !r.isFunc(fun.Sel) {
				// we assume builtins and type casts don't return nil
				return nil, nil
			}
			if doNotTrack {
				return nil, r.getFuncReturnProducers(fun.Sel, expr)
			}
			if litArgs() {
				if r.isPkgName(fun.X) {
					return TrackableExpr{&funcAssertionNode{
						decl: r.ObjectOf(fun.Sel).(*types.Func), args: expr.Args, call: expr}}, nil
				}
				if recv, _ := r.ParseExprAsProducer(fun.X, false); recv != nil {
					return append(recv, &funcAssertionNode{
						decl: r.ObjectOf(fun.Sel).(*types.Func), args: expr.Args, call: expr}), nil
				}
				// receiver is not trackable, use its return annotation
				return nil, r.getFuncReturnProducers(fun.Sel, expr)

			}
			// function call has non-literal args, so is not literal, use its return annotation
			return nil, r.getFuncReturnProducers(fun.Sel, expr)

		case *ast.FuncLit:
			// TODO: This case can possibly be combined with the case of *ast.Ident above.
			var funcIdent *ast.Ident

			if r.functionContext.functionConfig.EnableAnonymousFunc {
				funcIdent = getFuncIdent(expr, &r.functionContext)
			} else {
				// TODO: this is a temporary fix to handle the case of anonymous functions.
				//  Remove this once we have have enabled the anonymous function support.
				sig := r.Pass().TypesInfo.TypeOf(fun).(*types.Signature)
				if typeshelper.FuncIsErrReturning(sig) {
					return nil, []producer.ParsedProducer{producer.ShallowParsedProducer{Producer: &annotation.ProduceTrigger{
						Annotation: &annotation.TrustedFuncNonnil{ProduceTriggerNever: &annotation.ProduceTriggerNever{}},
						Expr:       expr,
					}}}
				}
			}

			if funcIdent == nil {
				return nil, nil
			}

			// non-builtin funcs
			if !doNotTrack && litArgs() {
				return TrackableExpr{&funcAssertionNode{
					decl: r.ObjectOf(funcIdent).(*types.Func), args: expr.Args, call: expr}}, nil
			}
			// function call has non-literal args, so is not literal, use its return annotation
			// alternatively, doNotTrack was set
			return nil, r.getFuncReturnProducers(funcIdent, expr)

		default:
			// this could result from calling a function returned anonymously from another function, such as f(4)(3), and
			// although theoretically we should track that, we're going to leave it as an unhandled edge case for now
			// TODO: consider handling this case (and similar case in backPropAcrossReturn)
			//
			// One shape is handled: a call through a returned function value whose signature
			// follows the error-returning pattern, e.g. `v, err := factory()()`. Without
			// producers its results would be reported as unassigned (#600). Nothing is known
			// about the returned function, so this follows the error-return contract: the
			// non-error results are nonnil only where the error check guards them (an unguarded
			// use becomes GuardMissing, see CheckGuardOnFullTrigger), and the error itself is
			// nilable. A type conversion such as `(func() (*int, error))(f)` yields a single
			// function value, not the signature's results, so it is excluded.
			if r.Pass().TypesInfo.Types[expr.Fun].IsType() {
				return nil, nil
			}
			// Resolve the callee first to preserve each result's nilability.
			if id := getFuncIdent(expr, &r.functionContext); id != nil {
				return nil, r.getFuncReturnProducers(id, expr)
			}
			sig := typeshelper.GetFuncSignature(r.Pass().TypesInfo.TypeOf(expr.Fun))
			if sig == nil || !typeshelper.FuncIsErrReturning(sig) {
				return nil, nil
			}
			numResults := sig.Results().Len()
			producers := make([]producer.ParsedProducer, numResults)
			for i := range producers {
				var ann annotation.ProducingAnnotationTrigger = &annotation.ProduceTriggerNever{NeedsGuard: true}
				if i == numResults-1 {
					ann = &annotation.ProduceTriggerTautology{}
				}
				producers[i] = producer.ShallowParsedProducer{Producer: &annotation.ProduceTrigger{
					Annotation: ann,
					Expr:       expr,
				}}
			}
			return nil, producers
		}
	case *ast.IndexExpr:
		recv, rproducers := r.ParseExprAsProducer(expr.X, false)

		if doNotTrack {
			return nil, parseDeepRead(recv, expr.X, expr, rproducers)
		}
		if recv != nil {
			// X part of the expression is trackable. Now we need to check if the index is stable or trackable.
			// If the index is not stable, it is still considered trackable if it falls into any of these categories:
			// - Index is a variable (e.g., `m[i]`)
			// - Index is a built-in function (e.g., `m[len(m)-1]`)
			// - Index is a field selector chain (e.g., `m[g.h.i]`)
			// - Index is an index expression whose operand and index are themselves trackable (e.g., `m[s[0]]`)
			// TODO: above non-literal indices should only be considered trackable if no reassignment is found between
			//  accesses. For example, `i := 0; if m[i] != nil { i = 10; return *m[i] }` should not be considered trackable
			//  as the index `i` is reassigned between accesses. Towards, we plan to add another analyzer pass based on
			//  SSA to determine if the index is reassigned between accesses.
			var isIndexTrackable func(expr ast.Expr) bool
			isIndexTrackable = func(expr ast.Expr) bool {
				switch index := expr.(type) {
				case *ast.Ident:
					return r.isVariable(index) || r.isStable(expr)
				case *ast.BinaryExpr:
					if index.Op == token.SUB || index.Op == token.ADD {
						return isIndexTrackable(index.X) && isIndexTrackable(index.Y)
					}
					return false
				case *ast.CallExpr:
					if fun, ok := index.Fun.(*ast.Ident); ok {
						if r.isBuiltIn(fun) || r.builtInConversionFuncBasicType(index) != nil {
							// `append` and `copy` may mutate their arguments, so the same expression
							// can evaluate to a different key on a later access (e.g., when the
							// appended-to slice shares its backing array with the appended slice).
							if fun.Name == "append" || fun.Name == "copy" {
								return false
							}
							// iterate over the arguments of the call expression
							for _, arg := range index.Args {
								if !isIndexTrackable(arg) {
									return false
								}
							}
							return true
						}
					}
					return false
				case *ast.SelectorExpr:
					return asthelper.IsFieldSelectorChain(index)
				case *ast.IndexExpr:
					return isIndexTrackable(index.X) && isIndexTrackable(index.Index)
				default:
					return r.isStable(expr)
				}
			}

			if isIndexTrackable(expr.Index) {
				// receiver is trackable and index is stable or trackable, so return an augmented path
				return append(recv, &indexAssertionNode{
					index:    expr.Index,
					valType:  r.Pass().TypesInfo.Types[expr].Type,
					recvType: r.Pass().TypesInfo.Types[expr.X].Type,
				}), nil
			}
			// index is non-trackable, so the expression is not trackable, just return nilable for index without check
			return nil, parseDeepRead(recv, expr.X, expr, rproducers)
		}
		// reciever is non-trackable, just return nilable for index without check
		return nil, parseDeepRead(recv, expr.X, expr, rproducers)
	case *ast.SliceExpr:
		// Slicing an array (or a pointer to an array) always yields a nonnil slice, since arrays
		// are value types and can never be nil; the resulting slice is backed by the array's
		// storage. For example, `var a [4]int; _ = a[:0]` is a nonnil (empty) slice. This holds
		// regardless of the indices, so we must check it before the `b[_:0:_]` case below (which
		// would otherwise wrongly treat `a[:0]` as a nilable empty slice).
		if typeshelper.IsDeeplyArrayOrArrayPtr(r.Pass().TypesInfo.TypeOf(expr.X)) {
			// Returning nil to indicate the slice expression results in a nonnil slice.
			return nil, nil
		}
		switch {
		// For slice expressions `b[_:0:_]`, the result is always an empty (nilable in
		// NilAway's eyes) slice. (`_` can be anything including empty.)
		case r.Pass().IsZero(expr.High):
			// We should create a nilable producer.
			return nil, []producer.ParsedProducer{producer.ShallowParsedProducer{
				Producer: &annotation.ProduceTrigger{
					Annotation: &annotation.ProduceTriggerTautology{},
					Expr:       expr,
				}}}
		// For slice expressions that start at index zero and whose other indices all evaluate to
		// zero when `b` is nil, the result's nilability depends on the nilability of the original
		// slice: slicing a nil slice this way yields nil, and slicing a nonnil slice always yields
		// a nonnil slice. This covers `b[0:]` and `b[:]` as well as length-bounded forms such as
		// `b[:len(b)]`, `b[:cap(b)]`, and `b[:min(len(b), n)]` (see isSafeSlicing). Since the
		// result is returned as the original slice's path, its elements are mapped onto the
		// original's elements at the same index, which is only correct when the low bound is
		// zero; length-bounded low bounds such as `b[len(b):]` or `b[min(len(b), 1):]` can be
		// nonzero for a nonnil slice and fall through to the default case below. Note that you
		// cannot give empty High in 3-index slices.
		case (expr.Low == nil || r.Pass().IsZero(expr.Low)) && r.isSafeSlicing(expr):
			// TODO: for now we directly return the trackable expression of the original slice. We
			// should instead properly create a trackable expression for the slice expression. See
			//  for more details.

			if doNotTrack {
				return nil, nil
			}
			// Return the trackable expression of the original slice
			return r.ParseExprAsProducer(expr.X, false)
		// For all other cases, the result must be a nonnil slice.
		default:
			// Returning nil to indicate the slice expression results in a nonnil slice.
			return nil, nil
		}
	case *ast.StarExpr:
		recv, rproducers := r.ParseExprAsProducer(expr.X, false)

		// TODO - if `recv` is trackable, then track expression instead, as in the index case

		return nil, parseDeepRead(recv, expr.X, expr, rproducers)
	case *ast.UnaryExpr:
		if expr.Op == token.ARROW {
			// we've found a receive expression
			_, rproducers := r.ParseExprAsProducer(expr.X, true)
			return nil, parseDeepRead(nil, expr.X, expr, rproducers)
		}
		if expr.Op == token.AND {
			// we treat a struct object pointer (e.g., &A{}) and struct object (e.g., A{}) identically for creating field producers
			if s := typeshelper.AsDeeplyStruct(r.Pass().TypesInfo.TypeOf(expr.X)); s != nil {
				return r.ParseExprAsProducer(expr.X, doNotTrack)
			}
		}
	case *ast.ParenExpr:
		// simply parse the underlying expression
		return r.ParseExprAsProducer(expr.X, doNotTrack)

	case *ast.CompositeLit:
		if r.functionContext.functionConfig.EnableStructInitCheck {
			rproducer := r.parseStructCreateExprAsProducer(expr, expr.Elts)
			if rproducer != nil {
				return nil, []producer.ParsedProducer{rproducer}
			}
		}
		return nil, nil
	}
	// TODO: right now this default case assumes that unhandled expressions are non-nil, consider changing this
	return nil, nil
}

// getFuncReturnProducers returns a list of producers that are triggered at the call expression
func (r *RootAssertionNode) getFuncReturnProducers(ident *ast.Ident, expr *ast.CallExpr) []producer.ParsedProducer {
	funcObj := r.ObjectOf(ident).(*types.Func)

	numResults := typeshelper.FuncNumResults(funcObj)
	isErrReturning := typeshelper.FuncIsErrReturning(funcObj.Signature())
	isOkReturning := typeshelper.FuncIsOkReturning(funcObj.Signature())

	producers := make([]producer.ParsedProducer, numResults)

	for i := 0; i < numResults; i++ {
		var retKey annotation.Key
		if r.hasCallSiteContract(funcObj, expr) {
			// Creates a new return site with location information at every call site for a
			// function with contracts. The return site is unique at every call site, even with the
			// same function called.
			retKey = annotation.NewCallSiteRetKey(funcObj, i, r.CallSiteLocationOf(expr))
		} else {
			retKey = annotation.RetKeyFromRetNum(funcObj, i)
		}

		var fieldProducers []*annotation.ProduceTrigger

		if r.functionContext.functionConfig.EnableStructInitCheck {
			fieldProducers = r.getFieldProducersForFuncReturns(funcObj, i)
		}

		var shallowAnnotation annotation.ProducingAnnotationTrigger = &annotation.FuncReturn{
			TriggerIfNilable: &annotation.TriggerIfNilable{
				Ann: retKey,

				// for an error-returning function, all but the last result are guarded
				// TODO: add an annotation that allows more results to escape from guarding
				// such as "error-nonnil" or "always-nonnil"
				NeedsGuard: (isErrReturning || isOkReturning) && i != numResults-1,
			},
			IsFromRichCheckEffectFunc: isErrReturning || isOkReturning,
		}
		// Parameter-sourced results use call-scoped sites; unresolved sources remain silent unless
		// the result is guarded, in which case the guarded return producer is kept so that an
		// unchecked error or ok result is still reported.
		if r.functionContext.functionConfig.EnableStructInitV2 && r.resultValueHasParamSource(funcObj, i) {
			if siteProducer, ok := r.shallowCallResultSiteProducer(expr, funcObj, i); ok {
				shallowAnnotation = siteProducer
			} else if !shallowAnnotation.NeedsGuardMatch() {
				shallowAnnotation = &annotation.ProduceTriggerNever{}
			}
		}

		if r.functionContext.guardedReceiverCalls[expr.Lparen] {
			shallowAnnotation = &annotation.ProduceTriggerNever{}
		}

		producers[i] = producer.DeepParsedProducer{
			ShallowProducer: &annotation.ProduceTrigger{
				Annotation: shallowAnnotation,
				Expr:       expr,
			},
			DeepProducer: &annotation.ProduceTrigger{
				Annotation: annotation.DeepNilabilityOfFuncRet(funcObj, i),
				Expr:       expr,
			},
			FieldProducers: fieldProducers,
		}
	}
	return producers
}

// getFuncValReturnProducers returns producers for the results of a call through a function value
// (e.g., `s.f()` where `f` is a field of function type). If the function value's signature follows
// the error-returning rich check effect pattern, all results but the last are guarded producers,
// mirroring the treatment of declared functions in getFuncReturnProducers.
// It returns nil if the signature does not follow the error-returning pattern.
func (r *RootAssertionNode) getFuncValReturnProducers(varObj *types.Var, expr *ast.CallExpr) []producer.ParsedProducer {
	// a function value may be declared with a named function type, so look at the underlying type
	sig, ok := varObj.Type().Underlying().(*types.Signature)
	if !ok {
		return nil
	}
	// only the error-returning pattern is supported for now: the rich check effect for
	// error returns (NodeTriggersFuncErrRet) already handles calls through function values,
	// while the ok-pattern effect does not, so ok-returning function values keep the previous
	// trusted behavior
	if !typeshelper.FuncIsErrReturning(sig) {
		return nil
	}

	numResults := sig.Results().Len()
	producers := make([]producer.ParsedProducer, numResults)
	for i := 0; i < numResults; i++ {
		producers[i] = producer.ShallowParsedProducer{Producer: &annotation.ProduceTrigger{
			Annotation: &annotation.FuncValReturn{
				TriggerIfNilable: &annotation.TriggerIfNilable{
					Ann: &annotation.FuncValRetAnnotationKey{VarDecl: varObj, RetNum: i},
					// for an error/ok-returning function value, all but the last result are guarded
					NeedsGuard: i != numResults-1,
				},
				IsFromRichCheckEffectFunc: true,
			},
			Expr: expr,
		}}
	}
	return producers
}

// parseStructCreateExprAsProducer parses composite expressions used to initialize a struct e.g. A{f1: v1, f2: v2}
func (r *RootAssertionNode) parseStructCreateExprAsProducer(expr ast.Expr, fieldInitializations []ast.Expr) producer.ParsedProducer {
	exprType := r.Pass().TypesInfo.TypeOf(expr)

	if structType := typeshelper.AsDeeplyStruct(exprType); structType != nil {
		numFields := structType.NumFields()
		fieldProducerArray := make([]*annotation.ProduceTrigger, numFields)

		for i := 0; i < numFields; i++ {
			fieldDecl := structType.Field(i)
			field := r.GetDeclaringIdent(fieldDecl)

			if typeshelper.TypeBarsNilness(fieldDecl.Type()) {
				// we do not create producers for fields that are not nilable
				continue
			}

			// extract the value assigned to the field in the composite
			fieldVal := asthelper.GetFieldVal(fieldInitializations, field.Name, numFields, i)

			if fieldVal == nil {
				// this means the field is not assigned any value, thus unassigned field should be produced
				fieldProducerArray[i] = &annotation.ProduceTrigger{Annotation: &annotation.UnassignedFld{ProduceTriggerTautology: &annotation.ProduceTriggerTautology{}}}
			} else {
				// do not track. Get producer for expression `fieldVal` assigned to the field
				_, fieldProducer := r.ParseExprAsProducer(fieldVal, true)
				if fieldProducer != nil {
					// since we only track field producers at depth one, we ignore deep producers from the field
					fieldProducerArray[i] = fieldProducer[0].GetShallow()
				} else {
					// If the field producer is nil, that means it is not a nilable expression
					fieldProducerArray[i] = &annotation.ProduceTrigger{Annotation: &annotation.ProduceTriggerNever{}}
				}
			}
		}

		return producer.DeepParsedProducer{
			ShallowProducer: &annotation.ProduceTrigger{Annotation: &annotation.ProduceTriggerNever{}},
			DeepProducer:    nil,
			FieldProducers:  fieldProducerArray,
		}
	}

	return nil
}
