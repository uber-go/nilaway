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

package issue17

// https://github.com/uber-go/nilaway/issues/17
// Both omitted pointer fields are nil in the zero-valued struct.
type project struct {
	id   *int
	name *string
}

func readProjectID() {
	p := project{}
	_ = *p.id // xfail:fn
}

func readProjectName() {
	p := project{}
	_ = *p.name // xfail:fn
}
