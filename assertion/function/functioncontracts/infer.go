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

package functioncontracts

import (
	"go/token"

	"go.uber.org/nilaway/util/typeshelper"
	"golang.org/x/tools/go/ssa"
)

// _maxNumTablesPerBlock is the maximum number of nilnessTables that we will keep for each block.
// If the number of nilnessTables exceeds this number, we will stop analyzing the function and
// infer nothing, out of performance consideration.
const _maxNumTablesPerBlock = 1024

// inferContracts infers function contracts for a function if it has no contracts written. It
// returns a list of inferred contracts, which may be empty if no contract is inferred but is never
// nil.
func inferContracts(fn *ssa.Function) Contracts {
	retInstrs := getReturnInstrs(fn) // TODO: Consider *ssa.Panic
	var scope nilnessScope
	// If every return is intrinsically nonnil, deriveContracts would suppress the
	// redundant nonnil->nonnil contract. Skip dataflow analysis in that case.
	emptyTable := nilnessTable{}
	allReturnsNonnil := true
	for _, ret := range retInstrs {
		if emptyTable.nilnessOf(&scope, ret.Results[0]) != isnonnil {
			allReturnsNonnil = false
			break
		}
	}
	if allReturnsNonnil {
		return nil
	}

	// No need of an expensive dataflow analysis if we can derive contracts from the return
	// instructions directly.
	if ctrs := deriveContracts(&scope, retInstrs, fn, nil, nil); len(ctrs) != 0 {
		return ctrs
	}

	param := contractParam(fn)

	// Add the entry block to the queue.
	// TODO: visit fn.Recover.
	blocks := make([]nilnessTableSet, len(fn.Blocks))
	seen := make([]bool, len(fn.Blocks))
	queue := []*ssa.BasicBlock{fn.Blocks[0]}
	var staged []nilnessTable

	for len(queue) > 0 {
		b := queue[0]
		queue = queue[1:]

		if b == fn.Blocks[0] {
			// The entry path is reachable even before we learn any facts.
			// Keep it at merges alongside paths with known phi inputs.
			staged = append(staged, emptyTable)
		}
		// Stage incoming tables before updating blocks[b.Index] so self-loops read a fixed snapshot.
		for predecessorIndex, predecessor := range b.Preds {
			predecessorTables := blocks[predecessor.Index].tables
			if len(predecessorTables) == 0 {
				// Unvisited and unreachable predecessors have no states to transfer.
				continue
			}
			condition := branch(predecessor)
			for _, table := range predecessorTables {
				learnedValue, learnedNilness, reachable := evalBranch(&scope, b, condition, table)
				if !reachable {
					continue
				}
				incoming := table
				if learnedValue != nil {
					incoming = table.clone()
					incoming.setNilness(&scope, learnedValue, learnedNilness)
				}
				staged = enterBlock(&scope, staged, b, predecessorIndex, param, incoming)
			}
		}

		var isUpdated bool
		set := &blocks[b.Index]
		for _, next := range staged {
			if set.add(next) {
				isUpdated = true
			}
		}
		staged = staged[:0]

		// Visit successors on the first visit or when any predecessor added a state.
		if seen[b.Index] && !isUpdated {
			continue
		}
		seen[b.Index] = true

		// Saved tables are never removed or modified. A counterexample at a return
		// therefore cannot be repaired by propagating more states through the graph.
		if blockHasContractCounterexample(&scope, b, param, set) {
			return nil
		}

		// TODO: nicely handle exponential explosion of tables.
		if len(set.tables) >= _maxNumTablesPerBlock {
			// Too many tables, we should give up inferring contracts for this function.
			return nil
		}

		// Add successors to queue since the nilness table set of this block has been updated.
		queue = append(queue, b.Succs...)
	}

	return deriveContracts(&scope, retInstrs, fn, blocks, seen)
}

type branchCondition struct {
	equalSuccessor    *ssa.BasicBlock
	notEqualSuccessor *ssa.BasicBlock
	binOp             *ssa.BinOp
}

// evalBranch reports whether the edge to successor is reachable under condition and table,
// along with any newly learned nilness fact.
func evalBranch(scope *nilnessScope, successor *ssa.BasicBlock, condition branchCondition, table nilnessTable) (ssa.Value, nilness, bool) {
	if condition.binOp == nil {
		return nil, unknown, true
	}

	// Put the known operand first if only one has known nilness.
	x, y := condition.binOp.X, condition.binOp.Y
	xnil, ynil := table.nilnessOf(scope, x), table.nilnessOf(scope, y)
	if xnil == unknown {
		y = x
		xnil, ynil = ynil, xnil
	}

	switch {
	case ynil != unknown:
		// Two nonnil values can differ. Only two nil values must be equal.
		if (successor == condition.equalSuccessor && xnil != ynil) || (successor == condition.notEqualSuccessor && xnil == isnil && ynil == isnil) {
			return nil, unknown, false
		}
	case successor == condition.equalSuccessor && xnil != unknown:
		return y, xnil, true
	case successor == condition.notEqualSuccessor && xnil == isnil:
		// Only inequality with nil proves the other operand is nonnil.
		return y, isnonnil, true
	}
	return nil, unknown, true
}

// enterBlock appends the states on entry to b along b.Preds[predecessorIndex] to destination.
func enterBlock(scope *nilnessScope, destination []nilnessTable, b *ssa.BasicBlock, predecessorIndex int, param *ssa.Parameter, incoming nilnessTable) []nilnessTable {
	next := incoming.clone()
	if !next.isEmpty() {
		// Instructions in b produce fresh values on each loop iteration.
		for _, instr := range b.Instrs {
			if value, ok := instr.(ssa.Value); ok {
				next.deleteEntry(scope, value)
			}
		}
	}

	// Phis execute in parallel. Read all operands from incoming,
	// including any previous values of phis in b.
	var paramPhis []*ssa.Phi
	for _, instr := range b.Instrs {
		phi, ok := instr.(*ssa.Phi)
		if !ok {
			break
		}
		input := phi.Edges[predecessorIndex]
		if state := incoming.nilnessOf(scope, input); state != unknown {
			next.setEntry(scope, phi, state)
		} else if input == param {
			paramPhis = append(paramPhis, phi)
		}
	}
	if len(paramPhis) == 0 {
		return append(destination, next)
	}

	// A phi that copies the parameter must have the same nilness as the
	// parameter. Two independent unknowns would lose this relationship.
	nilParam := next.clone()
	next.setEntry(scope, param, isnonnil)
	nilParam.setEntry(scope, param, isnil)
	for _, phi := range paramPhis {
		next.setEntry(scope, phi, isnonnil)
		nilParam.setEntry(scope, phi, isnil)
	}
	return append(destination, next, nilParam)
}

// deriveContracts checks nilness of parameter and return values at every exit block to infer
// contracts.
func deriveContracts(
	scope *nilnessScope,
	retInstrs []*ssa.Return,
	fn *ssa.Function,
	blocks []nilnessTableSet,
	seen []bool,
) Contracts {
	// TODO: verify other or multiple param/return contracts in the future; for now we consider
	//  contract(nonnil->nonnil) only.
	param := contractParam(fn)
	nonnilOrUnknownParamChoices := 0
	nilParamChoices := 0
	nonnilRetChoices := 0
	totalChoices := 0

	// We try to find a counterexample to nonnil->nonnil. If we find one, we immediately break out
	// of the loop and return the contract(nonnil->nonnil) does not hold. Otherwise, we will
	// move on to post-check before we can conclude the contaract(nonnil->nonnil) holds.
	for _, retInstr := range retInstrs {
		// b ends with a return
		ret := retInstr.Results[0]
		var tables []nilnessTable
		if blocks != nil && seen != nil && seen[retInstr.Block().Index] {
			tables = blocks[retInstr.Block().Index].tables
		} else {
			tables = []nilnessTable{{}}
		}
		for _, table := range tables {
			totalChoices++
			pNil := table.nilnessOf(scope, param)
			rNil := table.nilnessOf(scope, ret)
			// All the possibilities:
			// nonnil->nonnil     // OK
			// unknown->nonnil    // OK
			// nil->nonnil        // OK
			// nonnil->unknown    // counterexample to contract(nonnil->nonnil)
			// unknown->unknown   // two cases
			//   unknown->unknown // counterexample in general
			//   x->x             // OK if two unknown are the same value
			// nil->unknown       // OK
			// nonnil->nil        // counterexample to contract(nonnil->nonnil)
			// unknown->nil       // counterexample to contract(nonnil->nonnil)
			// nil->nil           // OK
			//
			if rNil == isnonnil {
				nonnilRetChoices++
			}
			if pNil == isnil {
				nilParamChoices++
				// nil param never leads to a counterexample to contract(nonnil->nonnil)
				continue
			}
			// pNil == isnonnil or unknown, rNil can be anything, i.e. isnonnil, unknown, isnil.
			nonnilOrUnknownParamChoices++
			if isContractCounterexample(param, ret, pNil, rNil) {
				return nil
			}
		}
	}

	// Post-check: we deny contract(nonnil->nonnil) for the following cases:
	//
	// 1. If the parameter is nil at every path, the contract nonnil->nonnil is trivially true, but
	// we suppress inferring such a useless contract to avoid the following overhead, such as
	// trigger duplication. However, I feel it is not possible that all paths have the parameter as
	// isnil, since the parameter always starts with unknown, and we do only branching nil and
	// nonnil.
	//
	// 2. It is essentially _->nonnil that holds for this function, so it is not necessary to
	// infer nonnil->nonnil.
	if (nilParamChoices == totalChoices && nonnilOrUnknownParamChoices == 0) ||
		nonnilRetChoices == totalChoices {
		return nil
	}

	// totalChoices > nilParamChoices >= 0 && totalChoices >= nonnilOrUnknownParamChoices > 0 &&
	// nonnilRetChoices < totalChoices

	// nonnil->nonnil is valid at all exit blocks
	return Contracts{
		{Ins: []ContractVal{NonNil}, Outs: []ContractVal{NonNil}},
	}
}

// contractParam returns the SSA parameter that the single input of a contract refers to: the
// declared parameter if there is one, otherwise the receiver of a method without declared
// parameters (e.g., `func (m *T) Get() *T`).
//
// For methods with a declared parameter, fn.Params[0] is the receiver, while the contract (and its
// application at call sites, which uses the declared argument and parameter annotation sites) is
// about the declared parameter, so we skip the receiver there. Otherwise, fluent methods that
// return their receiver (e.g., `func (z *Int) Neg(x *Int) *Int { ...; return z }`) would
// incorrectly match the `param == ret` rule via the receiver and be given a contract about `x`.
func contractParam(fn *ssa.Function) *ssa.Parameter {
	if fn.Signature.Params().Len() == 0 {
		// Only a method can reach here (see collectFunctionContracts), so fn.Params[0] is the
		// receiver.
		return fn.Params[0]
	}
	return fn.Params[len(fn.Params)-fn.Signature.Params().Len()]
}

// blockHasContractCounterexample reports whether a return block contains a state
// that rules out nonnil->nonnil.
func blockHasContractCounterexample(scope *nilnessScope, b *ssa.BasicBlock, param ssa.Value, set *nilnessTableSet) bool {
	if len(b.Instrs) == 0 {
		return false
	}

	ret, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return)
	if !ok {
		return false
	}

	result := ret.Results[0]
	for _, table := range set.tables {
		paramNilness := table.nilnessOf(scope, param)
		resultNilness := table.nilnessOf(scope, result)
		if isContractCounterexample(param, result, paramNilness, resultNilness) {
			return true
		}
	}
	return false
}

// isContractCounterexample reports whether a state rules out nonnil->nonnil.
// Unknown nilness also prevents inference, except when the parameter itself is returned.
func isContractCounterexample(param, ret ssa.Value, pNil, rNil nilness) bool {
	return pNil != isnil && rNil != isnonnil &&
		!(pNil == unknown && rNil == unknown && param == ret)
}

func getReturnInstrs(fn *ssa.Function) []*ssa.Return {
	returnInstrs := make([]*ssa.Return, 0)
	for _, b := range fn.Blocks {
		// len(x) still returns 0 when x is nil
		if len(b.Succs) != 0 || len(b.Instrs) == 0 {
			continue
		}
		// b is an exit block, either panic or return
		if instr, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return); ok {
			returnInstrs = append(returnInstrs, instr)
		}
	}
	return returnInstrs
}

// branch returns b's trailing == or != condition on nilable operands, or a zero branchCondition.
func branch(b *ssa.BasicBlock) branchCondition {
	if len(b.Instrs) == 0 {
		return branchCondition{}
	}
	ifInstr, ok := b.Instrs[len(b.Instrs)-1].(*ssa.If)
	if !ok {
		return branchCondition{}
	}
	binOp, ok := ifInstr.Cond.(*ssa.BinOp)
	// Check only one operand is sufficient since the two operands must have the same type.
	if !ok || typeshelper.TypeBarsNilness(binOp.X.Type()) {
		// not a binary comparison or the type cannot have nil as a value.
		return branchCondition{}
	}
	switch binOp.Op {
	case token.EQL:
		return branchCondition{equalSuccessor: b.Succs[0], notEqualSuccessor: b.Succs[1], binOp: binOp}
	case token.NEQ:
		return branchCondition{equalSuccessor: b.Succs[1], notEqualSuccessor: b.Succs[0], binOp: binOp}
	}
	return branchCondition{}
}
