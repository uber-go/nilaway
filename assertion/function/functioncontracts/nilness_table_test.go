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
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/ssa"
)

func TestAddNilnessTableWithUnknown(t *testing.T) {
	t.Parallel()

	// A missing key also reads as unknown, but the two paths are distinct.
	var scope nilnessScope
	firstValue, secondValue := new(ssa.Parameter), new(ssa.Parameter)
	var first, second, duplicate nilnessTable
	first.setEntry(&scope, firstValue, unknown)
	second.setEntry(&scope, secondValue, isnonnil)
	duplicate.setEntry(&scope, firstValue, unknown)

	var set nilnessTableSet
	require.True(t, set.add(first))
	require.True(t, set.add(second))
	require.Len(t, set.tables, 2)

	require.False(t, set.add(duplicate))
}

func TestNilnessTableHashOrderOverwriteAndDelete(t *testing.T) {
	t.Parallel()

	var scope nilnessScope
	firstValue, secondValue, thirdValue := new(ssa.Parameter), new(ssa.Parameter), new(ssa.Parameter)

	var first nilnessTable
	first.setEntry(&scope, firstValue, isnonnil)
	first.setEntry(&scope, secondValue, isnil)
	first.setEntry(&scope, thirdValue, unknown)

	var second nilnessTable
	second.setEntry(&scope, thirdValue, unknown)
	second.setEntry(&scope, firstValue, isnonnil)
	second.setEntry(&scope, secondValue, isnil)

	require.True(t, first.equals(second))
	require.Equal(t, first.hash, second.hash)

	// Explicit unknown must differ from an absent key in both equality and hash.
	var withoutThird nilnessTable
	withoutThird.setEntry(&scope, firstValue, isnonnil)
	withoutThird.setEntry(&scope, secondValue, isnil)
	require.False(t, first.equals(withoutThird))
	require.NotEqual(t, first.hash, withoutThird.hash)

	copied := first.clone()
	copied.deleteEntry(&scope, thirdValue)
	require.True(t, copied.equals(withoutThird))
	require.Equal(t, withoutThird.hash, copied.hash)
	copied.deleteEntry(&scope, thirdValue)
	require.True(t, copied.equals(withoutThird))
	require.Equal(t, withoutThird.hash, copied.hash)
	copied.deleteEntry(&scope, new(ssa.Parameter))
	require.True(t, copied.equals(withoutThird))

	copied.setNilness(&scope, secondValue, isnonnil)
	var expected nilnessTable
	expected.setEntry(&scope, firstValue, isnonnil)
	expected.setEntry(&scope, secondValue, isnonnil)
	require.True(t, copied.equals(expected))
	require.Equal(t, expected.hash, copied.hash)

	copied.setEntry(&scope, secondValue, unknown)
	copied.setEntry(&scope, secondValue, isnonnil)
	copied.setEntry(&scope, secondValue, isnonnil)
	require.True(t, copied.equals(expected))
	require.Equal(t, expected.hash, copied.hash)

	middleValue := &ssa.MakeInterface{X: firstValue}
	outerValue := &ssa.ChangeInterface{X: middleValue}
	var wrapped nilnessTable
	wrapped.setEntry(&scope, outerValue, isnonnil)
	wrapped.setNilness(&scope, outerValue, isnil)
	var expectedWrapped nilnessTable
	expectedWrapped.setEntry(&scope, outerValue, isnil)
	expectedWrapped.setEntry(&scope, middleValue, isnil)
	expectedWrapped.setEntry(&scope, firstValue, isnil)
	require.True(t, wrapped.equals(expectedWrapped))
	require.Equal(t, expectedWrapped.hash, wrapped.hash)

	copied.deleteEntry(&scope, firstValue)
	copied.deleteEntry(&scope, secondValue)
	require.True(t, copied.equals(nilnessTable{}))
	require.Zero(t, copied.hash)
}

func TestNilnessTableSetGrowthAndRehash(t *testing.T) {
	t.Parallel()

	var scope nilnessScope
	var set nilnessTableSet
	const totalTables = 65

	tables := make([]nilnessTable, totalTables)
	for i := range totalTables {
		if i > 0 { // leave tables[0] empty (hash == 0)
			tables[i].setEntry(&scope, new(ssa.Parameter), isnonnil)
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

	var scope nilnessScope
	var set nilnessTableSet
	const (
		totalTables   = 35
		collidingHash = ^uint64(0) // starts at mask so probes wrap to 0 at every size
	)

	tables := make([]nilnessTable, totalTables)
	for i := range totalTables {
		tables[i].setEntry(&scope, new(ssa.Parameter), isnonnil)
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

func TestNilnessTableOverflowWordsAndTrim(t *testing.T) {
	t.Parallel()

	var scope nilnessScope
	const valueCount = 160
	values := make([]ssa.Value, valueCount)
	for i := range values {
		values[i] = new(ssa.Parameter)
	}
	valueNilness := func(index int) nilness {
		return [3]nilness{isnil, isnonnil, unknown}[index%3]
	}

	var ascending nilnessTable
	for i, value := range values {
		ascending.setEntry(&scope, value, valueNilness(i))
	}

	var descending nilnessTable
	for i := len(values) - 1; i >= 0; i-- {
		descending.setEntry(&scope, values[i], valueNilness(i))
	}

	require.True(t, ascending.equals(descending))
	require.Equal(t, ascending.hash, descending.hash)
	require.Len(t, ascending.extra, 3)
	require.NotZero(t, ascending.extra[len(ascending.extra)-1])
	require.Equal(t, valueNilness(63), ascending.nilnessOf(&scope, values[63]))
	require.Equal(t, valueNilness(64), ascending.nilnessOf(&scope, values[64]))

	copied := ascending.clone()
	lastValue := values[valueCount-1]
	copied.setEntry(&scope, lastValue, isnonnil)
	require.Equal(t, isnil, ascending.nilnessOf(&scope, lastValue))
	require.Equal(t, isnonnil, copied.nilnessOf(&scope, lastValue))
	require.NotEqual(t, ascending.hash, copied.hash)
	require.False(t, ascending.equals(copied))

	// Deleting extra[1] while extra[2] is live leaves a middle zero word; deleting extra[2]
	// must cascade-trim down to extra[0].
	var inlineOnly nilnessTable
	for i := range 64 {
		inlineOnly.setEntry(&scope, values[i], valueNilness(i))
	}
	trimmed := ascending.clone()
	for i := 96; i < 128; i++ {
		trimmed.deleteEntry(&scope, values[i])
	}
	require.Len(t, trimmed.extra, 3)
	require.Zero(t, trimmed.extra[1])
	for i := 128; i < valueCount; i++ {
		trimmed.deleteEntry(&scope, values[i])
	}
	require.Len(t, trimmed.extra, 1)

	// Cloning and regrowing from a partially trimmed slice (len=1, cap=3) must stay isolated.
	regrownClone := trimmed.clone()
	regrownClone.setEntry(&scope, lastValue, isnonnil)
	require.Len(t, trimmed.extra, 1)
	require.Equal(t, unknown, trimmed.nilnessOf(&scope, lastValue))
	require.Len(t, regrownClone.extra, 3)
	require.Equal(t, isnonnil, regrownClone.nilnessOf(&scope, lastValue))

	trimmed.setEntry(&scope, lastValue, isnil)
	require.Equal(t, isnonnil, regrownClone.nilnessOf(&scope, lastValue))
	require.Equal(t, isnil, trimmed.nilnessOf(&scope, lastValue))
	trimmed.deleteEntry(&scope, lastValue)
	require.Len(t, trimmed.extra, 1)

	for i := 64; i < 96; i++ {
		trimmed.deleteEntry(&scope, values[i])
	}
	require.Nil(t, trimmed.extra)
	require.True(t, trimmed.equals(inlineOnly))
	require.Equal(t, inlineOnly.hash, trimmed.hash)
}

func TestNilnessTableDifferentialOracle(t *testing.T) {
	t.Parallel()

	var scope nilnessScope
	random := rand.New(rand.NewPCG(42, 7))
	// 45 shared base/middle/outer chains (135 values) span inline and multiple overflow words (extra[0..2]).
	values := make([]ssa.Value, 0, 135)
	for range 45 {
		base := new(ssa.Parameter)
		middle := &ssa.MakeInterface{X: base}
		outer := &ssa.ChangeInterface{X: middle}
		values = append(values, base, middle, outer)
	}

	var actualSet nilnessTableSet
	var expectedSet []map[ssa.Value]nilness

	setNilnessOracle := func(oracleTable map[ssa.Value]nilness, value ssa.Value, state nilness) {
		for value != nil {
			oracleTable[value] = state
			value = unwrap(value)
		}
	}
	setContains := func(items []map[ssa.Value]nilness, candidate map[ssa.Value]nilness) bool {
		for _, existing := range items {
			if maps.Equal(existing, candidate) {
				return true
			}
		}
		return false
	}
	checkTable := func(table nilnessTable, oracleTable map[ssa.Value]nilness) {
		require.Equal(t, uint32(len(oracleTable)), table.count)
		if len(table.extra) > 0 {
			require.NotZero(t, table.extra[len(table.extra)-1])
		}
		// Match nilnessOf, which checks unwrapped operands before looking up the value itself.
		var lookup func(ssa.Value) nilness
		lookup = func(current ssa.Value) nilness {
			if inner := unwrap(current); inner != nil {
				if unwrappedNilness := lookup(inner); unwrappedNilness != unknown {
					return unwrappedNilness
				}
			}
			return oracleTable[current]
		}
		for _, value := range values {
			require.Equal(t, lookup(value), table.nilnessOf(&scope, value))
		}
	}

	type snapshot struct {
		table       nilnessTable
		oracleTable map[ssa.Value]nilness
	}

	choices := [3]nilness{isnonnil, isnil, unknown}
	for range 500 {
		var table nilnessTable
		oracleTable := make(map[ssa.Value]nilness)
		var snapshots []snapshot

		operationCount := random.IntN(20)
		for range operationCount {
			value := values[random.IntN(len(values))]
			state := choices[random.IntN(3)]
			switch random.IntN(4) {
			case 0:
				table.setEntry(&scope, value, state)
				oracleTable[value] = state
			case 1:
				table.setNilness(&scope, value, state)
				setNilnessOracle(oracleTable, value, state)
			case 2:
				table.deleteEntry(&scope, value)
				delete(oracleTable, value)
			case 3:
				snapshots = append(snapshots, snapshot{table: table, oracleTable: maps.Clone(oracleTable)})
				table = table.clone()
			}
		}

		for _, saved := range snapshots {
			checkTable(saved.table, saved.oracleTable)
		}
		checkTable(table, oracleTable)

		expectedAdded := !setContains(expectedSet, oracleTable)
		if expectedAdded {
			expectedSet = append(expectedSet, oracleTable)
		}
		require.Equal(t, expectedAdded, actualSet.add(table))
	}
}

func TestInferContractsOverflowAndThreshold(t *testing.T) {
	t.Parallel()

	expectedContract := Contracts{{Ins: []ContractVal{NonNil}, Outs: []ContractVal{NonNil}}}
	require.Equal(t, expectedContract, inferContracts(buildSSAFunction(t, overflowFunctionSource(65, 8))))
	require.Equal(t, expectedContract, inferContracts(buildSSAFunction(t, branchFunctionSource(9))))
	require.Nil(t, inferContracts(buildSSAFunction(t, branchFunctionSource(10))))
}
