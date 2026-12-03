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

package issue256

// https://github.com/uber-go/nilaway/issues/256
// The lookup and write use the same stable slice-derived key.
func nestedMap() {
	outer := make(map[string]map[string]int)
	keys := []string{"a"}
	if _, ok := outer[keys[0]]; !ok {
		outer[keys[0]] = map[string]int{}
	}
	outer[keys[0]]["value"] = 1 // xfail:fp
}

// The loop bound is the same unchanged slice length used by the slice expression.
// https://github.com/uber-go/nilaway/issues/256#issuecomment-2163887667
// nilable(s)
func loopPrefix(s []int) {
	n := len(s)
	for i := 0; i < n; i++ {
		_ = s[0:i] // xfail:fp
	}
}
