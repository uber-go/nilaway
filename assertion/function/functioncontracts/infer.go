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
	"go/types"
	"hash/maphash"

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
	// If every return is intrinsically nonnil, deriveContracts would suppress the
	// redundant nonnil->nonnil contract. Skip dataflow analysis in that case.
	emptyTable := nilnessTable{}
	allReturnsNonnil := true
	for _, ret := range retInstrs {
		if emptyTable.nilnessOf(ret.Results[0]) != isnonnil {
			allReturnsNonnil = false
			break
		}
	}
	if allReturnsNonnil {
		return nil
	}

	nilnessTableSetByBB := make(map[*ssa.BasicBlock]nilnessTableSet)
	// No need of an expensive dataflow analysis if we can derive contracts from the return
	// instructions directly.
	if ctrs := deriveContracts(retInstrs, fn, nilnessTableSetByBB); len(ctrs) != 0 {
		return ctrs
	}

	param := contractParam(fn)

	// Add the entry block to the queue.
	// TODO: visit fn.Recover.
	var queue []*ssa.BasicBlock
	queue = append(queue, fn.Blocks[0])
	seen := make([]bool, len(fn.Blocks)) // seen[i] means we have visited block i at least once.
	var nilnessTableIndexByBasicBlock []nilnessTableIndex

	// Visit every block in the queue.
	for len(queue) > 0 {
		b := queue[0]
		queue = queue[1:]

		// Create a nilnessTableSet for this block if it doesn't exist.
		if _, ok := nilnessTableSetByBB[b]; !ok {
			nilnessTableSetByBB[b] = newNilnessTableSet()
		}

		// Propagate nilnessTables from predecessors. Union every predecessor's nilnessTableSet
		// into this block's nilnessTableSet.

		// Map each predecessor to the nilnessTables propagated from it.
		nilnessTablesUnderPred := make(map[*ssa.BasicBlock]nilnessTableSet)
		for _, pred := range b.Preds {
			var nilnessTableSetOfPred nilnessTableSet
			if !seen[pred.Index] {
				// Skip any predecessor that has not been visited yet.
				continue
			}
			if r, ok := nilnessTableSetByBB[pred]; ok && len(r) != 0 {
				nilnessTableSetOfPred = r
			} else {
				nilnessTableSetOfPred = newNilnessTableSet()
				nilnessTableSetOfPred, _ = add(nilnessTableSetOfPred, nilnessTable{})
			}
			nilnessTableSetUnderThisPred := newNilnessTableSet()
			var index nilnessTableIndex
			for _, table := range nilnessTableSetOfPred {
				// Copy all the existing values.
				nTable := table.copy()
				// Learn new nilness from the branch if any.
				lTable, ok := learnNilness(b, pred, table)
				if !ok {
					// conflict found when extending this table, we should drop this table.
					continue
				}
				nTable.addAll(lTable)
				nilnessTableSetUnderThisPred, _ = index.add(nilnessTableSetUnderThisPred, nTable)
			}
			nilnessTablesUnderPred[pred] = nilnessTableSetUnderThisPred
		}

		// Transfer nilness inside the block
		for _, instr := range b.Instrs {
			switch instr := instr.(type) {
			case *ssa.Phi:
				for i, cand := range instr.Edges {
					pred := b.Preds[i]
					if _, ok := nilnessTablesUnderPred[pred]; !ok {
						// There is no table set up for this predecessor because the predecessor is
						// skipped in the previous for loop, since it is not visited yet. We skip
						// it here as well.
						continue
					}
					for _, table := range nilnessTablesUnderPred[pred] {
						candNil := table.nilnessOf(cand)
						if candNil == unknown {
							// Do not save the nilness if it is unknown. There are two cases:
							// 1. the phi value cannot have nil as a valid value, e.g. it is an
							// int.
							// 2. the phi value can have nil as a valid value, but we do not know
							// the nilness of the value.
							continue
						}
						// Append the nilness of the phi value and the related values' nilness
						// expanded from the nilness of the phi value.
						table.expandNilness(instr, candNil)
					}
				}
				// TODO: function call, field addr, store, etc.
			}
		}

		// Update nilnessTableSetByBB for this block.
		var isUpdated bool
		for _, pred := range b.Preds {
			for _, table := range nilnessTablesUnderPred[pred] {
				if len(table) == 0 {
					continue
				}
				// Only save the table if it is not empty.
				var added bool
				set := nilnessTableSetByBB[b]
				if len(set) < _indexThreshold {
					nilnessTableSetByBB[b], added = add(set, table)
				} else {
					if nilnessTableIndexByBasicBlock == nil {
						nilnessTableIndexByBasicBlock = make([]nilnessTableIndex, len(fn.Blocks))
					}

					nilnessTableSetByBB[b], added = nilnessTableIndexByBasicBlock[b.Index].add(set, table)
				}

				// A later duplicate must not hide an earlier new table.
				isUpdated = isUpdated || added
			}
		}

		// No need to visit the successors if the nilness table set of this block is not updated.
		if seen[b.Index] && !isUpdated {
			continue
		}
		seen[b.Index] = true

		// Saved tables are never removed or modified. A counterexample at a return
		// therefore cannot be repaired by propagating more states through the graph.
		if blockHasContractCounterexample(b, param, nilnessTableSetByBB[b]) {
			return nil
		}

		// TODO: nicely handle exponential explosion of tables.
		if len(nilnessTableSetByBB[b]) >= _maxNumTablesPerBlock {
			// Too many tables, we should give up inferring contracts for this function.
			return nil
		}

		// Add successors to queue since the nilness table set of this block has been updated.
		queue = append(queue, b.Succs...)
	}

	return deriveContracts(retInstrs, fn, nilnessTableSetByBB)
}

// learnNilness learns nilness for the block succ, extended from one nilnessTable table of its
// predecessor pred. The function creates a new nilnessTable that stores **only newly learned**
// nilness for succ block and a bool flag that indicates whether a conflict is seen when going to
// succ block from pred block. If there is no a conflict, the bool flag is true, otherwise it is
// false. Note, when the bool flag is false, the returned nilnessTable can be empty because we do
// not learn nilness for al kinds of conditions. For now we support only what is supported in
// the function branch.
func learnNilness(succ *ssa.BasicBlock, pred *ssa.BasicBlock, table nilnessTable) (nilnessTable, bool) {
	lTable := nilnessTable{} // learned nilnessTable
	eqSucc, neSucc, binOp := branch(pred)
	// TODO: for now we learn nilness from only these two condition: ? == ? and ? != ?
	if binOp == nil || eqSucc == nil || neSucc == nil {
		// TODO: only binOp == nil is sufficient, but nilaway would not be happy with it.
		return lTable, true
	}
	// TODO: each successor should learn a different nilness in terms of the variable
	//  involved in the condition.
	xnil := table.nilnessOf(binOp.X)
	ynil := table.nilnessOf(binOp.Y)

	// Both operands are known of nilness.
	// Determine whether the branch is reachable.
	if xnil != unknown && ynil != unknown {
		if (xnil == ynil && succ == eqSucc) || (xnil != ynil && succ == neSucc) {
			return lTable, true
		}
		// conflict
		return lTable, false
	}

	// Only one operand is known of nilness.
	if ynil == unknown {
		// learn the nilness of Y
		if succ == eqSucc {
			lTable.expandNilness(binOp.Y, xnil)
		} else {
			lTable.expandNilness(binOp.Y, xnil.negate())
		}
	} else {
		// learn the nilness of X
		if succ == eqSucc {
			lTable.expandNilness(binOp.X, ynil)
		} else {
			lTable.expandNilness(binOp.X, ynil.negate())
		}
	}
	return lTable, true
}

// deriveContracts checks nilness of parameter and return values at every exit block to infer
// contracts.
func deriveContracts(
	retInstrs []*ssa.Return,
	fn *ssa.Function,
	nilnessTableSetByBB map[*ssa.BasicBlock]nilnessTableSet,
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
		tables := newNilnessTableSet()
		if r, ok := nilnessTableSetByBB[retInstr.Block()]; ok {
			tables = r
		} else {
			tables, _ = add(tables, nilnessTable{})
		}
		for _, table := range tables {
			totalChoices++
			pNil := table.nilnessOf(param)
			rNil := table.nilnessOf(ret)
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
func blockHasContractCounterexample(b *ssa.BasicBlock, param ssa.Value, tables nilnessTableSet) bool {
	if len(b.Instrs) == 0 {
		return false
	}

	ret, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return)
	if !ok {
		return false
	}

	result := ret.Results[0]
	for _, table := range tables {
		paramNilness := table.nilnessOf(param)
		resultNilness := table.nilnessOf(result)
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

// branch reports whether we can make a branch and learn nilness from the true and false successor.
// The function returns equal, not-equal successor and the binary operation iff
//
//	(1) b ends with an equality or inequality comparison;
//	(2) the operands can have nil as a valid value;
//
// Otherwise, the function returns all nil.
func branch(b *ssa.BasicBlock) (*ssa.BasicBlock, *ssa.BasicBlock, *ssa.BinOp) {
	ifInstr, ok := b.Instrs[len(b.Instrs)-1].(*ssa.If)
	if !ok {
		return nil, nil, nil
	}
	binOp, ok := ifInstr.Cond.(*ssa.BinOp)
	// Check only one operand is sufficient since the two operands must have the same type.
	if !ok || typeshelper.TypeBarsNilness(binOp.X.Type()) {
		// not a binary comparison or the type cannot have nil as a value.
		return nil, nil, nil
	}
	switch binOp.Op {
	case token.EQL:
		return b.Succs[0], b.Succs[1], binOp
	case token.NEQ:
		return b.Succs[1], b.Succs[0], binOp
	}
	return nil, nil, nil
}

// isBuiltinAppendCall reports if the call is a call to builtin append.
func isBuiltinAppendCall(v *ssa.Call) bool {
	// TODO: consider merge this and assertion.BuiltinAppend
	bi, ok := v.Call.Value.(*ssa.Builtin)
	if !ok {
		return false
	}
	return bi.Name() == "append"
}

type nilness int

func (n nilness) negate() nilness { return -n }

const (
	isnonnil         = -1
	unknown  nilness = 0
	isnil            = 1
)

var nilnessStrings = []string{"non-nil", "unknown", "nil"}

func (n nilness) String() string { return nilnessStrings[n+1] }

type nilnessTable map[ssa.Value]nilness

// nilnessOf reports whether v is definitely nil, definitely not nil, or unknown given the nilness
// table.
// Adapted from org_golang_x_tools/go/analysis/passes/nilness/nilness.go
func (t nilnessTable) nilnessOf(v ssa.Value) nilness {
	switch v := v.(type) {
	// unwrap ChangeInterface and Slice values recursively, to detect if underlying values have any
	// facts recorded or are otherwise known with regard to nilness.
	//
	// This work must be in addition to expanding facts about ChangeInterfaces during
	// inference/fact gathering because this covers cases where the nilness of a value is
	// intrinsic, rather than based on inferred facts, such as a zero value interface variable.
	// That said, this work alone would only inform us when facts are about underlying values,
	// rather than outer values, when the analysis is transitive in both directions.
	case *ssa.ChangeInterface:
		if underlying := t.nilnessOf(v.X); underlying != unknown {
			return underlying
		}
	case *ssa.MakeInterface:
		if underlying := t.nilnessOf(v.X); underlying != unknown {
			return underlying
		}
	case *ssa.Slice:
		if underlying := t.nilnessOf(v.X); underlying != unknown {
			return underlying
		}
	case *ssa.SliceToArrayPointer:
		nn := t.nilnessOf(v.X)
		// Get the length of underlying array pointer of slice
		if v.Type().(*types.Pointer).Elem().Underlying().(*types.Array).Len() > 0 {
			if nn == isnil {
				// We know that *(*[1]byte)(nil) is going to panic because of the conversion. So
				// return unknown to the caller, prevent useless nil deference reporting due to *
				// operator.
				return unknown
			}
			// Otherwise, the conversion will yield a non-nil pointer to array. Note that the
			// instruction can still panic if array length greater than slice length. If the value
			// is used by another instruction, that instruction can assume the panic did not happen
			// when that instruction is reached.
			return isnonnil
		}
		// In case array length is zero, the conversion result depends on nilness of the slice.
		if nn != unknown {
			return nn
		}
	case *ssa.Call:
		if !isBuiltinAppendCall(v) {
			break
		}
		// append(s, x) always returns a nonnil.
		if len(v.Call.Args) > 1 {
			return isnonnil
		}
		// append(s) depends on the nilability of s.
		return t.nilnessOf(v.Call.Args[0])
	}

	// Is value intrinsically nil or non-nil?
	switch v := v.(type) {
	case *ssa.Alloc,
		*ssa.FieldAddr,
		*ssa.FreeVar,
		*ssa.Function,
		*ssa.Global,
		*ssa.IndexAddr,
		*ssa.MakeChan,
		*ssa.MakeClosure,
		*ssa.MakeMap,
		*ssa.MakeSlice:
		return isnonnil
	case *ssa.Const:
		if v.IsNil() {
			return isnil // nil or zero value of a pointer-like type
		}
		return unknown // non-pointer
	}

	// Search table for the value.
	if nn, ok := t[v]; ok {
		return nn
	}

	// TODO: When we see a pointer indirection, we can check if the indirection of the same pointer
	//  has been saved in the table. If so, we can use the saved value.
	return unknown
}

// expandNilness takes a single known nilness and learn the set of nilness that can be known
// about it or any of its related values. Some operations, like ChangeInterface, have transitive
// nilness, such that if you know the underlying value is nil, you also know the value itself is
// nil, and vice versa. This operation allows callers to match on any of the related values in
// analyses, rather than just the one form of the value that happened to appear in a comparison.
//
// This work must be in addition to unwrapping values within nilnessOf because while this work
// helps give facts about transitively known values based on inferred facts, the recursive check
// within nilnessOf covers cases where nilness facts are intrinsic to the underlying value, such as
// a zero value interface variables.
//
// ChangeInterface is the only expansion currently supported, but others, like Slice, could be
// added. At this time, this tool does not check slice operations in a way this expansion could
// help, for example:
//
// var s []string
//
//	if s0 := s[:0]; s0 == nil {
//	  fmt.Println("s0 and s are both nil.")
//	}
//
// Adapted from org_golang_x_tools/go/analysis/passes/nilness/nilness.go
func (t nilnessTable) expandNilness(val ssa.Value, nn nilness) {
	if _, ok := t[val]; ok {
		// Don't reprocess.
		return
	}
	t[val] = nn
	switch v := val.(type) {
	case *ssa.ChangeInterface:
		t.expandNilness(v.X, nn)
	case *ssa.MakeInterface:
		t.expandNilness(v.X, nn)
	case *ssa.Call:
		if isBuiltinAppendCall(v) && len(v.Call.Args) == 1 {
			// append(s) always has the same nilness as s.
			t.expandNilness(v.Call.Args[0], nn)
		}
	}
}

// copy returns a copy of the nilnessTableSet.
func (t nilnessTable) copy() nilnessTable {
	cpt := make(nilnessTable, len(t))
	for k, v := range t {
		cpt[k] = v
	}
	return cpt
}

// equals returns if two nilnessTableSet are equal.
func (t nilnessTable) equals(other nilnessTable) bool {
	if len(t) != len(other) {
		return false
	}
	for k, v := range t {
		if other[k] != v {
			return false
		}
	}
	return true
}

// addAll adds all the entries from other to t.
func (t nilnessTable) addAll(other nilnessTable) {
	for k, v := range other {
		if r, ok := t[k]; !ok || r != v {
			t[k] = v
		}
	}
}

type nilnessTableSet []nilnessTable

func add(s nilnessTableSet, t nilnessTable) (nilnessTableSet, bool) {
	for _, v := range s {
		if v.equals(t) {
			return s, false
		}
	}
	return append(s, t), true
}

// Small sets are cheaper to scan than to hash.
const _indexThreshold = 8

var _nilnessTableSeed = maphash.MakeSeed()

// nilnessTableIndex indexes a single set in insertion order. Its tables must not be
// modified while the index is in use.
type nilnessTableIndex struct {
	first      map[uint64]int
	collisions map[uint64][]int
	linear     bool
}

func (t nilnessTable) fingerprint() (uint64, bool) {
	var h uint64
	for k, v := range t {
		// equals treats a missing key as unknown, so tables with explicit unknowns
		// cannot be compared using a hash of their entries.
		if v == unknown {
			return 0, false
		}

		h += maphash.Comparable(_nilnessTableSeed, struct {
			value   ssa.Value
			nilness nilness
		}{k, v})
	}
	return h, true
}

func (idx *nilnessTableIndex) add(s nilnessTableSet, t nilnessTable) (nilnessTableSet, bool) {
	if idx.linear || len(s) < _indexThreshold {
		return add(s, t)
	}

	fp, ok := t.fingerprint()
	if !ok {
		return idx.fallback(s, t)
	}

	if idx.first == nil {
		idx.first = make(map[uint64]int, len(s))
		for i, table := range s {
			key, ok := table.fingerprint()
			if !ok {
				return idx.fallback(s, t)
			}

			if _, ok := idx.first[key]; ok {
				idx.addCollision(key, i)
			} else {
				idx.first[key] = i
			}
		}
	}

	if first, ok := idx.first[fp]; ok {
		if s[first].equals(t) {
			return s, false
		}

		for _, i := range idx.collisions[fp] {
			if s[i].equals(t) {
				return s, false
			}
		}

		idx.addCollision(fp, len(s))
	} else {
		idx.first[fp] = len(s)
	}

	return append(s, t), true
}

func (idx *nilnessTableIndex) fallback(s nilnessTableSet, t nilnessTable) (nilnessTableSet, bool) {
	idx.first = nil
	idx.collisions = nil
	idx.linear = true
	return add(s, t)
}

func (idx *nilnessTableIndex) addCollision(key uint64, pos int) {
	if idx.collisions == nil {
		idx.collisions = make(map[uint64][]int)
	}

	idx.collisions[key] = append(idx.collisions[key], pos)
}

func newNilnessTableSet() nilnessTableSet {
	return make(nilnessTableSet, 0)
}
