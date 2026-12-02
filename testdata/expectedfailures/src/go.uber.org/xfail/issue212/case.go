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

package issue212

// https://github.com/uber-go/nilaway/issues/212
// The validator returns true only for a non-nil argument.
// nilable(p)
func present(p *int) bool { return p != nil }

// nilable(p)
func useValidatedPointer(p *int) {
	if present(p) {
		_ = *p // xfail:fp
	}
}
