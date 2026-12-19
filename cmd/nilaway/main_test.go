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

package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseFilePrefixesIgnoresEmptyEntries(t *testing.T) {
	t.Parallel()

	a, err := filepath.Abs("a.go")
	require.NoError(t, err)
	b, err := filepath.Abs("b.go")
	require.NoError(t, err)

	got, err := parseFilePrefixes("a.go, b.go,,")
	require.NoError(t, err)
	require.Equal(t, []string{a, b}, got)

	got, err = parseFilePrefixes(",")
	require.NoError(t, err)
	require.Empty(t, got)
}
