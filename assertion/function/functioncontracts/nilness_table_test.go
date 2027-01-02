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
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/ssa"
)

func TestAddNilnessTableWithUnknown(t *testing.T) {
	t.Parallel()

	// A missing key also reads as unknown, but the two paths are distinct.
	firstValue, secondValue := new(ssa.Parameter), new(ssa.Parameter)
	var first, second, duplicate nilnessTable
	first.setEntry(firstValue, unknown)
	second.setEntry(secondValue, isnonnil)
	duplicate.setEntry(firstValue, unknown)

	var set nilnessTableSet
	require.True(t, set.add(first))
	require.True(t, set.add(second))
	require.Len(t, set.tables, 2)

	require.False(t, set.add(duplicate))
}

func TestNilnessTableHashOrderOverwriteAndDelete(t *testing.T) {
	t.Parallel()

	firstValue, secondValue, thirdValue := new(ssa.Parameter), new(ssa.Parameter), new(ssa.Parameter)

	var first nilnessTable
	first.setEntry(firstValue, isnonnil)
	first.setEntry(secondValue, isnil)
	first.setEntry(thirdValue, unknown)

	var second nilnessTable
	second.setEntry(thirdValue, unknown)
	second.setEntry(firstValue, isnonnil)
	second.setEntry(secondValue, isnil)

	require.True(t, first.equals(second))
	require.Equal(t, first.hash, second.hash)

	// Explicit unknown must differ from an absent key in both equality and hash.
	var withoutThird nilnessTable
	withoutThird.setEntry(firstValue, isnonnil)
	withoutThird.setEntry(secondValue, isnil)
	require.False(t, first.equals(withoutThird))
	require.NotEqual(t, first.hash, withoutThird.hash)

	copied := first.clone()
	copied.deleteEntry(thirdValue)
	require.True(t, copied.equals(withoutThird))
	require.Equal(t, withoutThird.hash, copied.hash)
	copied.deleteEntry(thirdValue)
	require.True(t, copied.equals(withoutThird))
	require.Equal(t, withoutThird.hash, copied.hash)

	copied.setNilness(secondValue, isnonnil)
	var expected nilnessTable
	expected.setEntry(firstValue, isnonnil)
	expected.setEntry(secondValue, isnonnil)
	require.True(t, copied.equals(expected))
	require.Equal(t, expected.hash, copied.hash)

	copied.setEntry(secondValue, unknown)
	copied.setEntry(secondValue, isnonnil)
	copied.setEntry(secondValue, isnonnil)
	require.True(t, copied.equals(expected))
	require.Equal(t, expected.hash, copied.hash)

	middleValue := &ssa.MakeInterface{X: firstValue}
	outerValue := &ssa.ChangeInterface{X: middleValue}
	var wrapped nilnessTable
	wrapped.setEntry(outerValue, isnonnil)
	wrapped.setNilness(outerValue, isnil)
	var expectedWrapped nilnessTable
	expectedWrapped.setEntry(outerValue, isnil)
	expectedWrapped.setEntry(middleValue, isnil)
	expectedWrapped.setEntry(firstValue, isnil)
	require.True(t, wrapped.equals(expectedWrapped))
	require.Equal(t, expectedWrapped.hash, wrapped.hash)

	copied.deleteEntry(firstValue)
	copied.deleteEntry(secondValue)
	require.True(t, copied.equals(nilnessTable{}))
	require.Zero(t, copied.hash)
}

func TestNilnessTableSetGrowthAndRehash(t *testing.T) {
	t.Parallel()

	var set nilnessTableSet
	const totalTables = 65

	tables := make([]nilnessTable, totalTables)
	for i := range totalTables {
		if i > 0 { // leave tables[0] empty (hash == 0)
			tables[i].setEntry(new(ssa.Parameter), isnonnil)
		}
		require.True(t, set.add(tables[i]))
		previousBucketCount := len(set.buckets)
		require.False(t, set.add(tables[i].clone()))
		require.Len(t, set.buckets, previousBucketCount) // duplicates never trigger rehash
		if i < _indexThreshold {
			require.Nil(t, set.buckets)
		} else {
			require.NotEmpty(t, set.buckets)
			require.Zero(t, len(set.buckets)&(len(set.buckets)-1), "buckets must be power of 2")
			require.LessOrEqual(t, len(set.tables)*2, len(set.buckets))
		}
	}

	require.Len(t, set.tables, totalTables)
	for i, expected := range tables {
		require.True(t, set.tables[i].equals(expected), "index %d", i)
		require.False(t, set.add(expected.clone()), "index %d", i)
	}
}

func TestNilnessTableSetCollisions(t *testing.T) {
	t.Parallel()

	var set nilnessTableSet
	const (
		totalTables   = 35
		collidingHash = ^uint64(0) // starts at mask so probes wrap to 0 at every size
	)

	tables := make([]nilnessTable, totalTables)
	for i := range totalTables {
		tables[i].setEntry(new(ssa.Parameter), isnonnil)
		tables[i].hash = collidingHash
		require.True(t, set.add(tables[i]), "index %d", i)
	}

	require.Len(t, set.tables, totalTables)
	require.NotEmpty(t, set.buckets)
	for i, table := range tables {
		require.False(t, set.add(table.clone()), "index %d", i)
		require.True(t, set.tables[i].equals(table), "index %d", i)
	}
}
