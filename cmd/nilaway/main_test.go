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
	"reflect"
	"testing"
)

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
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := versionFlagValue(tt.args); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("versionFlagValue(%q) = %q, want %q", tt.args, got, tt.want)
			}
		})
	}
}
