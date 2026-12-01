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

package issue138

// The counting loop makes the slice long enough before the slice expression.
// https://github.com/uber-go/nilaway/issues/138
func countingLoop() {
	var sl []*int
	for i := 0; i < 100; i++ {
		sl = append(sl, &i)
	}
	print(sl[:10]) // xfail:fp
}
