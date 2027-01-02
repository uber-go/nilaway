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
	"go/types"

	"go.uber.org/nilaway/annotation"
	"go.uber.org/nilaway/util/analysishelper"
	"go.uber.org/nilaway/util/typeshelper"
	"golang.org/x/tools/go/analysis/passes/buildssa"
)

type funcAssertionNode struct {
	assertionNodeCommon

	// declaring identifier for this function
	decl *types.Func
	args []ast.Expr
	// call identifies the source call for result annotations and parameter-sourced results.
	call *ast.CallExpr
}

func (f *funcAssertionNode) MinimalString() string {
	return fmt.Sprintf("func<%s>", f.decl.Name())
}

// DefaultTrigger for a function node is that function's return annotation
func (f *funcAssertionNode) DefaultTrigger() annotation.ProducingAnnotationTrigger {
	if typeshelper.FuncNumResults(f.decl) != 1 {
		panic("only functions with singular result should be entered into the assertion tree")
	}

	// Parameter-sourced results use call-scoped sites instead of the shared return.
	if root := f.Root(); root != nil && root.functionContext.functionConfig.EnableStructInitV2 &&
		root.resultValueHasParamSource(f.decl, 0) {
		if f.call != nil {
			if siteProducer, ok := root.shallowCallResultSiteProducer(f.call, f.decl, 0); ok {
				return siteProducer
			}
		}
		return &annotation.ProduceTriggerNever{}
	}

	if root := f.Root(); root != nil && f.hasCallSiteReturn(root) {
		return &annotation.FuncReturn{
			TriggerIfNilable: &annotation.TriggerIfNilable{
				Ann: annotation.NewCallSiteRetKey(f.decl, 0, root.CallSiteLocationOf(f.call))}}
	}

	if f.decl.Type().(*types.Signature).Recv() != nil {
		return &annotation.MethodReturn{
			TriggerIfNilable: &annotation.TriggerIfNilable{
				Ann: annotation.RetKeyFromRetNum(f.decl, 0)}}
	}
	return &annotation.FuncReturn{
		TriggerIfNilable: &annotation.TriggerIfNilable{
			Ann: annotation.RetKeyFromRetNum(f.decl, 0)}}
}

// hasCallSiteReturn reports whether a tracked call such as f(nil) can use a return
// trigger duplicated by duplicateFullTriggersFromContractedFunctionsToCallers.
func (f *funcAssertionNode) hasCallSiteReturn(root *RootAssertionNode) bool {
	if f.call == nil || f.decl.Pkg() != root.Pass().Pkg || !root.hasCallSiteContract(f.decl, f.call) {
		return false
	}
	// A single error result uses UseAsErrorResult, which is not duplicated as a UseAsReturn.
	if typeshelper.FuncIsErrReturning(f.decl.Signature()) {
		return false
	}
	// A bodyless declaration can have a handwritten contract but no return triggers.
	fn := root.Pass().ResultOf[buildssa.Analyzer].(*buildssa.SSA).Pkg.Prog.FuncValue(f.decl)
	if fn == nil || len(fn.Blocks) == 0 {
		return false
	}
	// Declaration annotations constrain the shared return, not its duplicates.
	_, fromDecl := f.resultAnnotation(root)
	return !fromDecl
}

func (f *funcAssertionNode) resultAnnotation(root *RootAssertionNode) (annotation.Val, bool) {
	annotations := root.Pass().ResultOf[annotation.Analyzer].(*analysishelper.Result[*annotation.ObservedMap])
	site := annotation.CallSite{Fun: f.decl, Location: root.CallSiteLocationOf(f.call)}
	return annotations.Res.ShallowResult(site, 0)
}

// BuildExpr for a function node adds that function to `expr` as a method call
func (f *funcAssertionNode) BuildExpr(expr ast.Expr) ast.Expr {
	root := f.Root()
	if root == nil {
		panic("f.BuildExpr should only be called on nodes present in a valid assertion tree")
	}
	genFunc := func() ast.Expr {
		if expr == nil {
			return root.GetDeclaringIdent(f.decl)
		}
		return &ast.SelectorExpr{
			X:   expr,
			Sel: root.GetDeclaringIdent(f.decl),
		}
	}
	call := &ast.CallExpr{Fun: genFunc(), Args: f.args}
	if f.call != nil {
		// ProcessEntry looks this call up again using its original annotation site.
		call.Lparen = f.call.Lparen
	}
	return call
}
