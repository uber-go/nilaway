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

package issue150

// https://github.com/uber-go/nilaway/issues/150
// With a valid root and an absent children key, the assertion sees a nil interface.
func readChildren(data map[string]any) []any {
	root, ok := data["root"].(map[string]any)
	if !ok {
		return nil
	}
	return root["children"].([]any) // xfail:fn
}

func missingChildren() []any {
	data := map[string]any{"root": map[string]any{}}
	return readChildren(data)
}
