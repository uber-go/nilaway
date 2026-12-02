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

package issue292

// https://github.com/uber-go/nilaway/issues/292
// The integer sentinel is set only on the same path that assigns a non-nil pointer.
func correlatedAssignment(p *int) {
	var result *int
	var ready int
	if p != nil {
		result = p
		ready = 1
	}
	if ready == 1 {
		_ = *result // xfail:fp
	}
}

func call() { correlatedAssignment(new(int)) }
