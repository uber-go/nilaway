//	Copyright (c) 2023 Uber Technologies, Inc.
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

package diagnostic

import (
	"go/token"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAttachAdditionalConsumersSortsSimilarConflicts(t *testing.T) {
	t.Parallel()

	nilPath := []node{{producerRepr: "nil argument"}}
	newConflict := func(line, offset int, directArgument bool) conflict {
		position := token.Position{Filename: "example.go", Offset: offset, Line: line, Column: 2}
		return conflict{
			position: position,
			flow: nilFlow{
				nilPath:    nilPath,
				nonnilPath: []node{{consumerPosition: position, consumerRepr: "dereferenced"}},
			},
			directArgument: directArgument,
		}
	}

	primary := newConflict(1, 5, false)
	existing := newConflict(3, 25, false)
	groups := []conflict{primary}
	groups[0].addSimilarConflict(existing)
	additional := []conflict{newConflict(4, 35, true), newConflict(2, 15, true)}

	groups = attachAdditionalConsumers(groups, []conflict{primary, existing}, additional, true)

	require.Len(t, groups, 1)
	require.Equal(t, primary.position, groups[0].position)
	require.Len(t, groups[0].similarConflicts, 3)
	require.Equal(t, additional[1].position, groups[0].similarConflicts[0].position)
	require.Equal(t, existing.position, groups[0].similarConflicts[1].position)
	require.Equal(t, additional[0].position, groups[0].similarConflicts[2].position)
	require.Contains(t, groups[0].String(),
		`(Same nil source could also cause potential nil panic(s) at 3 other place(s): "example.go:2:2", "example.go:3:2", and "example.go:4:2".)`)
}

func TestAttachAdditionalConsumersDeduplicatesPerNilPath(t *testing.T) {
	t.Parallel()

	first := token.Position{Filename: "example.go", Offset: 5, Line: 1, Column: 2}
	second := token.Position{Filename: "example.go", Offset: 15, Line: 2, Column: 2}
	newConflict := func(producerRepr string, position token.Position, directArgument bool) conflict {
		return conflict{
			position: position,
			flow: nilFlow{
				nilPath:    []node{{producerRepr: producerRepr}},
				nonnilPath: []node{{consumerPosition: position, consumerRepr: "dereferenced"}},
			},
			directArgument: directArgument,
		}
	}

	ordinary := []conflict{
		newConflict("nil from caller1", first, false),
		newConflict("nil from caller2", first, false),
	}
	additional := []conflict{
		newConflict("nil from caller1", second, true),
		newConflict("nil from caller2", second, true),
		newConflict("nil from caller1", second, true),
		newConflict("nil from caller2", first, true),
	}
	reversed := slices.Clone(additional)
	slices.Reverse(reversed)
	for _, consumers := range [][]conflict{additional, reversed} {
		groups := attachAdditionalConsumers(slices.Clone(ordinary), ordinary, consumers, true)
		require.Len(t, groups, len(ordinary))
		for i, group := range groups {
			require.Len(t, group.similarConflicts, 1)
			require.Equal(t, second, group.similarConflicts[0].position)
			require.Equal(t, ordinary[i].flow.nilPath, group.similarConflicts[0].flow.nilPath)
		}
	}
}
