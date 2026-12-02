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

package issue295

// https://github.com/uber-go/nilaway/issues/295
// The pointer is initialized on the only path that passes the error guard.
type failure struct{}

func (failure) Error() string { return "failure" }

func switchAssignment() {
	var p *string
	var err error
	mode := 1
	switch mode {
	case 1:
		value := "one"
		p = &value
	default:
		err = failure{}
	}
	if err != nil {
		return
	}
	_ = *p // xfail:fp
}

func branchAssignment() {
	var p *string
	var err error
	mode := 1
	if mode == 1 {
		value := "one"
		p = &value
	} else {
		err = failure{}
	}
	if err != nil {
		return
	}
	_ = *p // xfail:fp
}
