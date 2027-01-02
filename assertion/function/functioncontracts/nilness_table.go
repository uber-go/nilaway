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
	"go/types"
	"maps"

	"golang.org/x/tools/go/ssa"
)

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

const (
	isnonnil nilness = -1
	unknown  nilness = 0
	isnil    nilness = 1
)

var nilnessStrings = []string{"non-nil", "unknown", "nil"}

func (n nilness) String() string { return nilnessStrings[n+1] }

// nilnessTable maps SSA values to their nilness (including explicit unknown keys).
// Once a table is added to a nilnessTableSet it must not be mutated.
type nilnessTable struct {
	entries map[ssa.Value]nilness
}

func (t nilnessTable) isEmpty() bool {
	return len(t.entries) == 0
}

func (t nilnessTable) clone() nilnessTable {
	if t.isEmpty() {
		return nilnessTable{}
	}
	return nilnessTable{entries: maps.Clone(t.entries)}
}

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
	if nn, ok := t.entries[v]; ok {
		return nn
	}

	// TODO: When we see a pointer indirection, we can check if the indirection of the same pointer
	//  has been saved in the table. If so, we can use the saved value.
	return unknown
}

func (t *nilnessTable) setEntry(value ssa.Value, state nilness) {
	if t.entries == nil {
		t.entries = make(map[ssa.Value]nilness)
	}
	t.entries[value] = state
}

func (t *nilnessTable) deleteEntry(value ssa.Value) {
	delete(t.entries, value)
}

// unwrap returns the inner value with identical nilness to value, or nil.
func unwrap(value ssa.Value) ssa.Value {
	switch value := value.(type) {
	case *ssa.ChangeInterface:
		return value.X
	case *ssa.MakeInterface:
		return value.X
	case *ssa.Call:
		if isBuiltinAppendCall(value) && len(value.Call.Args) == 1 {
			// append(s) always has the same nilness as s.
			return value.Call.Args[0]
		}
	}
	return nil
}

// setNilness records value -> state and its unwrapped operands, overwriting existing entries.
func (t *nilnessTable) setNilness(value ssa.Value, state nilness) {
	for value != nil {
		t.setEntry(value, state)
		value = unwrap(value)
	}
}

func (t nilnessTable) equals(other nilnessTable) bool {
	return maps.Equal(t.entries, other.entries)
}

// nilnessTableSet is an append-only, ordered, deduplicated set of immutable nilnessTables.
type nilnessTableSet struct {
	tables []nilnessTable
}

// add inserts t into s if an equal table is not already present, returning whether s changed.
func (s *nilnessTableSet) add(t nilnessTable) bool {
	for _, existing := range s.tables {
		if existing.equals(t) {
			return false
		}
	}
	s.tables = append(s.tables, t)
	return true
}
