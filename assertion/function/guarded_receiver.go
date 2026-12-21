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

package function

import (
	"go/token"

	"golang.org/x/tools/go/ssa"
)

// guardedReceiverCalls finds calls where the caller and callee test the same boolean
// field of the same receiver, and the method returns that receiver on the taken edge.
// Reading the field already requires a non-nil receiver. Record only that call's
// left parenthesis, since other calls to the same method can still return nil.
func guardedReceiverCalls(funcs []*ssa.Function) map[token.Pos]bool {
	calls := make(map[token.Pos]bool)
	for _, fn := range funcs {
		for _, block := range fn.Blocks {
			field := branchField(block)
			if field == nil {
				continue
			}
			for edge, succ := range block.Succs {
				// The guard must be the only way to reach the call. Require the call
				// immediately after the test so even an aliased write cannot invalidate it.
				if len(succ.Preds) != 1 {
					continue
				}
				call, ok := succ.Instrs[0].(*ssa.Call)
				if !ok || !call.Pos().IsValid() || len(call.Call.Args) != 1 || call.Call.Args[0] != field.X {
					continue
				}
				if returnsReceiverOnEdge(call.Call.StaticCallee(), field.Field, edge) {
					calls[call.Pos()] = true
				}
			}
		}
	}
	return calls
}

// branchField recognizes a branch immediately following a load of a boolean field.
// SSA represents a negated condition by swapping the successors.
func branchField(block *ssa.BasicBlock) *ssa.FieldAddr {
	n := len(block.Instrs)
	if n < 2 || len(block.Succs) != 2 {
		return nil
	}
	branch, ok := block.Instrs[n-1].(*ssa.If)
	if !ok {
		return nil
	}
	load, ok := block.Instrs[n-2].(*ssa.UnOp)
	if !ok || load.Op != token.MUL || branch.Cond != load {
		return nil
	}
	field, _ := load.X.(*ssa.FieldAddr)
	return field
}

func returnsReceiverOnEdge(fn *ssa.Function, fieldIndex, edge int) bool {
	if fn == nil || fn.Signature.Recv() == nil || len(fn.Blocks) == 0 {
		return false
	}
	// The method must start with just the field address, load and branch.
	// In particular, it cannot change the field before testing it.
	entry := fn.Blocks[0]
	field := branchField(entry)
	if len(entry.Instrs) != 3 || field == nil || field.X != fn.Params[0] || field.Field != fieldIndex {
		return false
	}
	ret, ok := entry.Succs[edge].Instrs[0].(*ssa.Return)
	return ok && len(ret.Results) == 1 && ret.Results[0] == fn.Params[0]
}
