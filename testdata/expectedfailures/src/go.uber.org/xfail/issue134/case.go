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

package issue134

// https://github.com/uber-go/nilaway/issues/134
// The named length guard makes the slicing operation safe independently of the helper.
func guardedSlice() []string {
	s := getSlice()
	hasMore := len(s) > 1
	if hasMore {
		s = s[:1] // xfail:fp
	}
	return s
}

func getSlice() []string {
	var s []string
	appendThroughPointer(&s)
	return s
}

func appendThroughPointer(p *[]string) {
	if p != nil {
		*p = append(*p, "a")
	}
}
