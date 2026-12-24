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

package functioncontracts

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/ssa"
)

func TestNilnessTableFingerprint(t *testing.T) {
	t.Parallel()

	x, y := new(ssa.Parameter), new(ssa.Parameter)
	a := nilnessTable{x: isnil, y: isnonnil}
	b := nilnessTable{y: isnonnil, x: isnil}
	want, ok := a.fingerprint()
	require.True(t, ok)
	for range 16 {
		got, ok := b.fingerprint()
		require.True(t, ok)
		require.Equal(t, want, got)
	}

	_, ok = (nilnessTable{x: unknown}).fingerprint()
	require.False(t, ok)
}

func TestIndexedNilnessTableSet(t *testing.T) {
	t.Parallel()

	x, y := new(ssa.Parameter), new(ssa.Parameter)
	a, b := nilnessTable{x: unknown}, nilnessTable{y: isnil}
	known := make(nilnessTableSet, _indexThreshold+2)
	for i := range known {
		known[i] = nilnessTable{x: isnil, new(ssa.Parameter): isnonnil}
	}

	for _, tc := range []struct {
		name   string
		prefix nilnessTableSet
		suffix nilnessTableSet
		linear bool
	}{
		{name: "known", prefix: known, suffix: nilnessTableSet{known[0], {}, {}, {x: isnil, y: isnonnil}, {y: isnonnil, x: isnil}}},
		{name: "storedUnknown", prefix: nilnessTableSet{a, b}, suffix: known, linear: true},
		{name: "incomingUnknown", prefix: known, suffix: nilnessTableSet{b, a, b, known[0]}, linear: true},
		{name: "unknownCandidateAfterPromotion", prefix: known, suffix: nilnessTableSet{a, b, a, known[0]}, linear: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var idx nilnessTableIndex
			var got, want nilnessTableSet
			for _, batch := range []nilnessTableSet{tc.prefix, tc.suffix, tc.prefix} {
				for _, table := range batch {
					got, want = compareTableInsertion(t, &idx, got, want, table)
				}
			}

			require.Equal(t, tc.linear, idx.linear)
			require.Equal(t, tc.linear, idx.first == nil)
		})
	}
}

func TestIndexedNilnessTableCollision(t *testing.T) {
	t.Parallel()

	var idx nilnessTableIndex
	var got, want nilnessTableSet
	for range _indexThreshold + 1 {
		got, want = compareTableInsertion(t, &idx, got, want, nilnessTable{new(ssa.Parameter): isnonnil})
	}

	candidate := nilnessTable{new(ssa.Parameter): isnil}
	fp, ok := candidate.fingerprint()
	require.True(t, ok)
	// Simulate an existing, distinct table with the same fingerprint.
	idx.first[fp] = 0
	got, want = compareTableInsertion(t, &idx, got, want, candidate)
	compareTableInsertion(t, &idx, got, want, maps.Clone(candidate))
}

func compareTableInsertion(t *testing.T, idx *nilnessTableIndex, got, want nilnessTableSet, table nilnessTable) (nilnessTableSet, nilnessTableSet) {
	t.Helper()
	got, added := idx.add(got, table)
	want, wantAdded := add(want, table)
	require.Equal(t, wantAdded, added)
	require.True(t, slices.EqualFunc(want, got, maps.Equal[nilnessTable, nilnessTable]), "table contents or insertion order differ")

	return got, want
}

func TestInferContractsUnknownComparisonInLoop(t *testing.T) {
	t.Parallel()

	fn := buildSSAFunction(t, `package p
		type T struct { x, y *int; more bool }
		func f(p *T) *T {
			if p == nil { return nil }
			r := p
			for p.more {
				if p.x == p.y { r = new(T) } else { r = p }
			}
			return r
		}`, "f")
	require.Equal(t, Contracts{{Ins: []ContractVal{NonNil}, Outs: []ContractVal{NonNil}}}, inferContracts(fn))
}
