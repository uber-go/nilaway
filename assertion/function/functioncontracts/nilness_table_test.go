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
