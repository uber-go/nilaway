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

package inference

import (
	"fmt"
	"go/token"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/nilaway/util/orderedmap"
)

func newUndeterminedVal() *UndeterminedVal {
	return &UndeterminedVal{
		Implicants: orderedmap.New[primitiveSite, primitiveFullTrigger](),
		Implicates: orderedmap.New[primitiveSite, primitiveFullTrigger](),
	}
}

func testEdgeTrigger(line int) primitiveFullTrigger {
	return primitiveFullTrigger{Position: token.Position{Line: line}}
}

func TestInferredValDiff(t *testing.T) {
	t.Parallel()

	s1, s2 := primitiveSite{Repr: "s1"}, primitiveSite{Repr: "s2"}
	s3, s4 := primitiveSite{Repr: "s3"}, primitiveSite{Repr: "s4"}
	t1, t2, t3, t4 := testEdgeTrigger(1), testEdgeTrigger(2), testEdgeTrigger(3), testEdgeTrigger(4)

	t.Run("unchanged undetermined returns nil false", func(t *testing.T) {
		t.Parallel()

		v := newUndeterminedVal()
		v.Implicants.Store(s1, t1)
		v.Implicates.Store(s2, t2)
		snap := snapshotInferredVal(v)

		diff, ok := inferredValDiff(v, snap)
		require.False(t, ok)
		require.Nil(t, diff)
	})

	t.Run("appended implicants and implicates exported in order", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name           string
			addImplicants  []orderedmap.Pair[primitiveSite, primitiveFullTrigger]
			addImplicates  []orderedmap.Pair[primitiveSite, primitiveFullTrigger]
			wantImplicants []orderedmap.Pair[primitiveSite, primitiveFullTrigger]
			wantImplicates []orderedmap.Pair[primitiveSite, primitiveFullTrigger]
		}{
			{
				name:           "implicants only",
				addImplicants:  []orderedmap.Pair[primitiveSite, primitiveFullTrigger]{{Key: s3, Value: t3}, {Key: s4, Value: t4}},
				wantImplicants: []orderedmap.Pair[primitiveSite, primitiveFullTrigger]{{Key: s3, Value: t3}, {Key: s4, Value: t4}},
			},
			{
				name:           "implicates only",
				addImplicates:  []orderedmap.Pair[primitiveSite, primitiveFullTrigger]{{Key: s3, Value: t3}, {Key: s4, Value: t4}},
				wantImplicates: []orderedmap.Pair[primitiveSite, primitiveFullTrigger]{{Key: s3, Value: t3}, {Key: s4, Value: t4}},
			},
			{
				name:           "both sides",
				addImplicants:  []orderedmap.Pair[primitiveSite, primitiveFullTrigger]{{Key: s3, Value: t3}},
				addImplicates:  []orderedmap.Pair[primitiveSite, primitiveFullTrigger]{{Key: s4, Value: t4}},
				wantImplicants: []orderedmap.Pair[primitiveSite, primitiveFullTrigger]{{Key: s3, Value: t3}},
				wantImplicates: []orderedmap.Pair[primitiveSite, primitiveFullTrigger]{{Key: s4, Value: t4}},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				v := newUndeterminedVal()
				v.Implicants.Store(s1, t1)
				v.Implicates.Store(s2, t2)
				snap := snapshotInferredVal(v)

				for _, p := range tc.addImplicants {
					v.Implicants.Store(p.Key, p.Value)
				}
				for _, p := range tc.addImplicates {
					v.Implicates.Store(p.Key, p.Value)
				}

				diff, ok := inferredValDiff(v, snap)
				require.True(t, ok)
				got, isUndet := diff.(*UndeterminedVal)
				require.True(t, isUndet)
				require.NotNil(t, got.Implicants)
				require.NotNil(t, got.Implicates)
				assertOrderedMapPairs(t, got.Implicants, tc.wantImplicants)
				assertOrderedMapPairs(t, got.Implicates, tc.wantImplicates)
			})
		}
	})

	t.Run("in-place edge update via Store is not re-exported", func(t *testing.T) {
		t.Parallel()

		v := newUndeterminedVal()
		v.Implicants.Store(s1, t1)
		v.Implicates.Store(s2, t2)
		snap := snapshotInferredVal(v)

		// Overwrite existing edges in place without adding new keys.
		v.Implicants.Store(s1, t3)
		v.Implicates.Store(s2, t4)

		diff, ok := inferredValDiff(v, snap)
		require.False(t, ok)
		require.Nil(t, diff)

		// Appending a new key afterwards exports only the new key.
		v.Implicates.Store(s3, t3)
		diff, ok = inferredValDiff(v, snap)
		require.True(t, ok)
		got := diff.(*UndeterminedVal)
		assertOrderedMapPairs(t, got.Implicants, nil)
		assertOrderedMapPairs(t, got.Implicates, []orderedmap.Pair[primitiveSite, primitiveFullTrigger]{{Key: s3, Value: t3}})
	})

	t.Run("undetermined to determined exports DeterminedVal", func(t *testing.T) {
		t.Parallel()

		v := newUndeterminedVal()
		v.Implicants.Store(s1, t1)
		snap := snapshotInferredVal(v)

		for _, det := range []*DeterminedVal{
			{Bool: TrueBecauseShallowConstraint{}},
			{Bool: FalseBecauseShallowConstraint{}},
		} {
			diff, ok := inferredValDiff(det, snap)
			require.True(t, ok)
			require.Same(t, det, diff)
		}
	})

	t.Run("determined to agreeing determined returns nil false", func(t *testing.T) {
		t.Parallel()

		for _, pair := range [][2]*DeterminedVal{
			{{Bool: TrueBecauseShallowConstraint{}}, {Bool: TrueBecauseAnnotation{}}},
			{{Bool: FalseBecauseShallowConstraint{}}, {Bool: FalseBecauseAnnotation{}}},
		} {
			snap := snapshotInferredVal(pair[0])
			diff, ok := inferredValDiff(pair[1], snap)
			require.False(t, ok)
			require.Nil(t, diff)
		}
	})

	t.Run("determined to conflicting determined panics", func(t *testing.T) {
		t.Parallel()

		trueVal := &DeterminedVal{Bool: TrueBecauseAnnotation{}}
		falseVal := &DeterminedVal{Bool: FalseBecauseAnnotation{}}

		require.Panics(t, func() {
			inferredValDiff(falseVal, snapshotInferredVal(trueVal))
		})
		require.Panics(t, func() {
			inferredValDiff(trueVal, snapshotInferredVal(falseVal))
		})
	})

	t.Run("determined to undetermined panics", func(t *testing.T) {
		t.Parallel()

		det := &DeterminedVal{Bool: TrueBecauseAnnotation{}}
		undet := newUndeterminedVal()
		undet.Implicants.Store(s1, t1)

		require.Panics(t, func() {
			inferredValDiff(undet, snapshotInferredVal(det))
		})
	})

	t.Run("undetermined with fewer pairs than snapshot panics", func(t *testing.T) {
		t.Parallel()

		smaller := newUndeterminedVal()
		smaller.Implicants.Store(s1, t1)
		smaller.Implicates.Store(s2, t2)

		require.Panics(t, func() {
			inferredValDiff(smaller, upstreamSnapshot{implicantsLen: 2, implicatesLen: 1})
		})
		require.Panics(t, func() {
			inferredValDiff(smaller, upstreamSnapshot{implicantsLen: 1, implicatesLen: 2})
		})
	})
}

func assertOrderedMapPairs(
	t *testing.T,
	m *orderedmap.OrderedMap[primitiveSite, primitiveFullTrigger],
	want []orderedmap.Pair[primitiveSite, primitiveFullTrigger],
) {
	t.Helper()
	require.Len(t, m.Pairs, len(want))
	for i, w := range want {
		require.Equal(t, w.Key, m.Pairs[i].Key)
		require.Equal(t, w.Value, m.Pairs[i].Value)
	}
}

func buildUndeterminedVal(numImplicants, numImplicates int) *UndeterminedVal {
	v := newUndeterminedVal()
	for i := range numImplicants {
		site := primitiveSite{Repr: fmt.Sprintf("implicant-%d", i)}
		v.Implicants.Store(site, testEdgeTrigger(i+1))
	}
	for i := range numImplicates {
		site := primitiveSite{Repr: fmt.Sprintf("implicate-%d", i)}
		v.Implicates.Store(site, testEdgeTrigger(i+1))
	}
	return v
}

var (
	benchDiffSink InferredVal
	benchBoolSink bool
)

func BenchmarkUpstreamSnapshotAndDiff(b *testing.B) {
	const baseEdgesPerSide = 1000

	for _, deltaPerSide := range []int{0, 2} {
		name := fmt.Sprintf("edges=%d/delta=%d", baseEdgesPerSide*2, deltaPerSide*2)
		b.Run(name, func(b *testing.B) {
			base := buildUndeterminedVal(baseEdgesPerSide, baseEdgesPerSide)
			current := buildUndeterminedVal(baseEdgesPerSide+deltaPerSide, baseEdgesPerSide+deltaPerSide)
			b.ReportAllocs()

			for b.Loop() {
				snap := snapshotInferredVal(base)
				benchDiffSink, benchBoolSink = inferredValDiff(current, snap)
			}
		})
	}
}
