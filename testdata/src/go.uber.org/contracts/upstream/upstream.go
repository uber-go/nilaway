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

package upstream

// NonnilToNonnil returns a nonnil pointer when its argument is nonnil.
func NonnilToNonnil(v *int) *int {
	if v != nil {
		return new(int)
	}
	return nil
}

// T has a method whose inferred contract is about its receiver.
type T int

// Self returns nil only for a nil receiver.
func (t *T) Self() *T {
	if t == nil {
		return nil
	}
	return t
}
