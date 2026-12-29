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

package config

import (
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/analysis"
)

func TestSplitList(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"single", "a", []string{"a"}},
		{"several", "a,b,c", []string{"a", "b", "c"}},
		{"trailing comma", "a,", []string{"a"}},
		{"leading comma", ",a", []string{"a"}},
		{"empty entry in the middle", "a,,b", []string{"a", "b"}},
		{"whitespace around entries", " a , b ", []string{"a", "b"}},
		{"only separators", ", ,", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, splitList(tt.in))
		})
	}
}

func TestRunKeepsDefaultIncludeWhenFlagHasNoEntries(t *testing.T) { //nolint:paralleltest
	require.NoError(t, Analyzer.Flags.Set(IncludePkgsFlag, ","))
	t.Cleanup(func() { _ = Analyzer.Flags.Set(IncludePkgsFlag, "") })

	res, err := run(&analysis.Pass{Analyzer: Analyzer})
	require.NoError(t, err)

	conf, ok := res.(*Config)
	require.True(t, ok)
	require.Equal(t, []string{""}, conf.includePkgs)
}
