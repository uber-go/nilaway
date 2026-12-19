//	Copyright (c) 2026 Uber Technologies, Inc.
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
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNolintContainsNilAway(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want bool
	}{
		{"bare nolint", "//nolint", true},
		{"bare nolint with explanation", "//nolint // reason", true},
		{"all", "//nolint:all", true},
		{"nilaway", "//nolint:nilaway", true},
		{"nilaway among others", "//nolint:staticcheck,nilaway", true},
		{"nilaway after a comma and space", "//nolint:staticcheck, nilaway", true},
		{"nilaway padded with spaces", "//nolint: nilaway ", true},
		{"other linter only", "//nolint:staticcheck", false},
		{"not a nolint directive", "// nolinter", false},
		{"nolint as a prefix of a word", "//nolintfoo", false},
		{"unrelated comment", "// some comment", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, nolintContainsNilAway(tt.text))
		})
	}
}
