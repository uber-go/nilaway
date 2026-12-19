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

package main

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

// valueFlags is the set of flags that take a value in the tests below. The real
// set comes from the flag package once the flags are registered.
func valueFlags(name string) bool {
	return name == "include-pkgs"
}

func TestVersionFlagTakesNoValue(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		args []string
		want []string
	}{
		{
			name: "bare -V",
			args: []string{"nilaway", "-V"},
			want: []string{"nilaway", "-V=full"},
		},
		{
			name: "bare --V",
			args: []string{"nilaway", "--V"},
			want: []string{"nilaway", "-V=full"},
		},
		{
			name: "-V before a package",
			args: []string{"nilaway", "-V", "./..."},
			want: []string{"nilaway", "-V=full", "./..."},
		},
		{
			name: "an explicit value is left alone",
			args: []string{"nilaway", "-V=full"},
			want: []string{"nilaway", "-V=full"},
		},
		{
			name: "no version flag",
			args: []string{"nilaway", "-all", "./..."},
			want: []string{"nilaway", "-all", "./..."},
		},
		{
			name: "-V after --",
			args: []string{"nilaway", "--", "-V"},
			want: []string{"nilaway", "--", "-V"},
		},
		{
			name: "-V after a package, where flag parsing has stopped",
			args: []string{"nilaway", "./pkg", "-V"},
			want: []string{"nilaway", "./pkg", "-V"},
		},
		{
			name: "-V as the value of another flag",
			args: []string{"nilaway", "-include-pkgs", "-V", "./..."},
			want: []string{"nilaway", "-include-pkgs", "-V", "./..."},
		},
		{
			name: "-V is a flag when the flag before it carries its value inline",
			args: []string{"nilaway", "-include-pkgs=pkg", "-V", "./..."},
			want: []string{"nilaway", "-include-pkgs=pkg", "-V=full", "./..."},
		},
		{
			name: "-V after a boolean flag",
			args: []string{"nilaway", "-all", "-V", "./..."},
			want: []string{"nilaway", "-all", "-V=full", "./..."},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := rewriteVersionFlag(tt.args, valueFlags); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("rewriteVersionFlag(%q) = %q, want %q", tt.args, got, tt.want)
			}
		})
	}
}

// The driver's own value flags are registered after the rewrite runs, so they
// have to be named, and these cases go through the production lookup.
func TestVersionFlagAfterDriverValueFlags(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		args []string
		want []string
	}{
		{
			name: "-V after -cpuprofile and its file",
			args: []string{"nilaway", "-cpuprofile", "cpu.out", "-V"},
			want: []string{"nilaway", "-cpuprofile", "cpu.out", "-V=full"},
		},
		{
			name: "-V is the value of -memprofile",
			args: []string{"nilaway", "-memprofile", "-V", "./pkg"},
			want: []string{"nilaway", "-memprofile", "-V", "./pkg"},
		},
		{
			name: "-V after -trace and its file",
			args: []string{"nilaway", "-trace", "trace.out", "-V", "./..."},
			want: []string{"nilaway", "-trace", "trace.out", "-V=full", "./..."},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := versionFlagValue(tt.args); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("versionFlagValue(%q) = %q, want %q", tt.args, got, tt.want)
			}
		})
	}
}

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
