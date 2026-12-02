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

package issue215

// https://github.com/uber-go/nilaway/issues/215
// The first two arms exhaust all cases where p is nil.
type record struct{ field *int }

// nilable(p)
func exhaustiveSwitch(p *record, b bool) {
	switch {
	case p == nil && b:
	case p == nil && !b:
	case p.field == nil: // xfail:fp
	}
}
