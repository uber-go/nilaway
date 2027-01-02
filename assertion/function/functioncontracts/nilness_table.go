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
	"hash/maphash"
	"slices"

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

type valueID uint32

var _nilnessTableSeed = maphash.Comparable(maphash.MakeSeed(), uint64(0))

// SplitMix64 finalizer.
func entryHash(id valueID, code uint64) uint64 {
	mixed := (uint64(id)<<2 | code) ^ _nilnessTableSeed
	mixed = (mixed ^ (mixed >> 30)) * 0xbf58476d1ce4e5b9
	mixed = (mixed ^ (mixed >> 27)) * 0x94d049bb133111eb
	return mixed ^ (mixed >> 31)
}

const (
	_laneAbsent uint64 = iota
	_laneNonNil
	_laneNil
	_laneUnknown
)

const (
	_laneMask     = uint64(0b11)
	_lanesPerWord = 32
	_inlineWords  = 2 // 64 values inline
)

func lanePosition(id valueID) (wordIndex int, bitShift uint) {
	return int(id / _lanesPerWord), uint(id%_lanesPerWord) * 2
}

func nilnessCode(state nilness) uint64 {
	switch state {
	case isnonnil:
		return _laneNonNil
	case isnil:
		return _laneNil
	case unknown:
		return _laneUnknown
	default:
		panic("invalid nilness value")
	}
}

// nilnessScope assigns dense IDs to SSA values within a single inferContracts call.
type nilnessScope struct {
	idByValue map[ssa.Value]valueID
}

func (s *nilnessScope) lookup(value ssa.Value) (valueID, bool) {
	if s.idByValue == nil {
		return 0, false
	}
	id, ok := s.idByValue[value]
	return id, ok
}

func (s *nilnessScope) intern(value ssa.Value) valueID {
	if s.idByValue == nil {
		s.idByValue = make(map[ssa.Value]valueID)
	}
	if id, ok := s.idByValue[value]; ok {
		return id
	}
	id := valueID(len(s.idByValue))
	s.idByValue[value] = id
	return id
}

// nilnessTable packs 2-bit nilness lanes indexed by nilnessScope IDs.
// Once added to a nilnessTableSet it must not be mutated.
type nilnessTable struct {
	extra  []uint64 // overflow words; no trailing zeros
	inline [_inlineWords]uint64
	hash   uint64 // sum of entryHash(id, code) across entries
	count  uint32
}

func (t nilnessTable) isEmpty() bool {
	return t.count == 0
}

func (t nilnessTable) lane(id valueID) uint64 {
	wordIndex, bitShift := lanePosition(id)
	if wordIndex < _inlineWords {
		return (t.inline[wordIndex] >> bitShift) & _laneMask
	}
	extraIndex := wordIndex - _inlineWords
	if extraIndex >= len(t.extra) {
		return _laneAbsent
	}
	return (t.extra[extraIndex] >> bitShift) & _laneMask
}

func (t nilnessTable) clone() nilnessTable {
	if len(t.extra) > 0 {
		t.extra = slices.Clone(t.extra)
	}
	return t
}

// nilnessOf reports whether v is definitely nil, definitely not nil, or unknown given the nilness
// table.
// Adapted from org_golang_x_tools/go/analysis/passes/nilness/nilness.go
func (t nilnessTable) nilnessOf(scope *nilnessScope, v ssa.Value) nilness {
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
		if underlying := t.nilnessOf(scope, v.X); underlying != unknown {
			return underlying
		}
	case *ssa.MakeInterface:
		if underlying := t.nilnessOf(scope, v.X); underlying != unknown {
			return underlying
		}
	case *ssa.Slice:
		if underlying := t.nilnessOf(scope, v.X); underlying != unknown {
			return underlying
		}
	case *ssa.SliceToArrayPointer:
		nn := t.nilnessOf(scope, v.X)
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
		return t.nilnessOf(scope, v.Call.Args[0])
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
	if id, ok := scope.lookup(v); ok {
		switch t.lane(id) {
		case _laneNonNil:
			return isnonnil
		case _laneNil:
			return isnil
		}
	}

	// TODO: When we see a pointer indirection, we can check if the indirection of the same pointer
	//  has been saved in the table. If so, we can use the saved value.
	return unknown
}

func (t *nilnessTable) setEntry(scope *nilnessScope, value ssa.Value, state nilness) {
	newCode := nilnessCode(state)
	id := scope.intern(value)
	wordIndex, bitShift := lanePosition(id)
	mask := _laneMask << bitShift

	var wordPointer *uint64
	if wordIndex < _inlineWords {
		wordPointer = &t.inline[wordIndex]
	} else {
		extraIndex := wordIndex - _inlineWords
		if extraIndex >= len(t.extra) {
			extra := make([]uint64, extraIndex+1)
			copy(extra, t.extra)
			t.extra = extra
		}
		wordPointer = &t.extra[extraIndex]
	}
	word := *wordPointer
	previousCode := (word >> bitShift) & _laneMask
	if previousCode == newCode {
		return
	}
	*wordPointer = (word &^ mask) | (newCode << bitShift)
	if previousCode == _laneAbsent {
		t.count++
	} else {
		t.hash -= entryHash(id, previousCode)
	}
	t.hash += entryHash(id, newCode)
}

func (t *nilnessTable) deleteEntry(scope *nilnessScope, value ssa.Value) {
	id, ok := scope.lookup(value)
	if !ok {
		return
	}
	wordIndex, bitShift := lanePosition(id)

	var wordPointer *uint64
	if wordIndex < _inlineWords {
		wordPointer = &t.inline[wordIndex]
	} else {
		extraIndex := wordIndex - _inlineWords
		if extraIndex >= len(t.extra) {
			return
		}
		wordPointer = &t.extra[extraIndex]
	}
	previousCode := (*wordPointer >> bitShift) & _laneMask
	if previousCode == _laneAbsent {
		return
	}
	*wordPointer &^= _laneMask << bitShift
	t.count--
	t.hash -= entryHash(id, previousCode)

	trimmedLength := len(t.extra)
	for trimmedLength > 0 && t.extra[trimmedLength-1] == 0 {
		trimmedLength--
	}
	if trimmedLength == 0 {
		t.extra = nil
	} else {
		t.extra = t.extra[:trimmedLength]
	}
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
func (t *nilnessTable) setNilness(scope *nilnessScope, value ssa.Value, state nilness) {
	for value != nil {
		t.setEntry(scope, value, state)
		value = unwrap(value)
	}
}

func (t nilnessTable) equals(other nilnessTable) bool {
	return t.count == other.count &&
		t.hash == other.hash &&
		t.inline == other.inline &&
		slices.Equal(t.extra, other.extra)
}

const (
	_indexThreshold     = 8
	_initialBucketCount = 32 // power of 2 >= 2 * (_indexThreshold + 1)
)

// nilnessTableSet is an append-only, ordered, deduplicated set of immutable nilnessTables.
type nilnessTableSet struct {
	tables  []nilnessTable
	buckets []int32 // nil until more than _indexThreshold items are added; 0 = empty, >0 = 1-based index into tables
}

func (s *nilnessTableSet) rehash(bucketCount int) {
	buckets := make([]int32, bucketCount)
	for i := range s.tables {
		buckets[findEmptySlot(buckets, s.tables[i].hash)] = int32(i + 1)
	}
	s.buckets = buckets
}

func findEmptySlot(buckets []int32, hash uint64) int {
	mask := len(buckets) - 1
	for slot := int(hash & uint64(mask)); ; slot = (slot + 1) & mask {
		if buckets[slot] == 0 {
			return slot
		}
	}
}

// add inserts t into s if an equal table is not already present, returning whether s changed.
func (s *nilnessTableSet) add(t nilnessTable) bool {
	if s.buckets == nil {
		for _, existing := range s.tables {
			if existing.equals(t) {
				return false
			}
		}
		s.tables = append(s.tables, t)
		if len(s.tables) > _indexThreshold {
			s.rehash(_initialBucketCount)
		}
		return true
	}

	mask := len(s.buckets) - 1
	for slot := int(t.hash & uint64(mask)); ; slot = (slot + 1) & mask {
		entry := s.buckets[slot]
		if entry == 0 {
			s.tables = append(s.tables, t)
			if len(s.tables)*2 > len(s.buckets) {
				s.rehash(len(s.buckets) * 2)
			} else {
				s.buckets[slot] = int32(len(s.tables))
			}
			return true
		}
		if s.tables[entry-1].equals(t) {
			return false
		}
	}
}
