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

package issue317

// https://github.com/uber-go/nilaway/issues/317
// The range-over-function iterator yields a nil pointer on its second iteration.
// https://github.com/uber-go/nilaway/issues/317#issuecomment-5635216273
type seq func(func(*int) bool)

func values(s []*int) seq {
	return func(yield func(*int) bool) {
		for i := 0; i < len(s); i++ {
			if !yield(s[i]) {
				break
			}
		}
	}
}

func rangeOverFunction() {
	for p := range values([]*int{new(int), nil}) {
		_ = *p // xfail:fn
	}
}
