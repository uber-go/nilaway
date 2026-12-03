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

package issue336

// https://github.com/uber-go/nilaway/issues/336
// An empty input returns a one-element fallback; a nonempty input appends at least once.
func fromIf(input []int) []*int {
	if len(input) > 0 {
		var result []*int
		for _, n := range input {
			result = append(result, &n)
		}
		return result
	}
	return []*int{new(int)}
}

func readIfResult() {
	s := fromIf([]int{1, 2})
	p := s[0] // xfail:fp
	_ = *p
}

func fromSwitch(input []int) []*int {
	switch len(input) {
	case 0:
		return []*int{new(int)}
	default:
		var result []*int
		for _, n := range input {
			result = append(result, &n)
		}
		return result
	}
}

func readSwitchResult() {
	s := fromSwitch([]int{1, 2})
	p := s[0] // xfail:fp
	_ = *p
}
