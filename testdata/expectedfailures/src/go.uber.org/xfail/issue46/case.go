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

package issue46

// https://github.com/uber-go/nilaway/issues/46
// The nested slice literal is the only assignment associating the implementation with the interface.
// The implementation returns its nil argument unchanged.
type identity interface{ value(*int) *int }

type implementation struct{}

func (implementation) value(p *int) *int { return p }

func nestedLiteral() {
	values := [][]identity{{&implementation{}}}
	impl := values[0][0]
	res := impl.value(nil)
	_ = *res // xfail:fn
}
