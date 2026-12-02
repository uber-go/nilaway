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

package issue339

// https://github.com/uber-go/nilaway/issues/339
// The pointer field is explicitly set to nil in the returned object.
type record struct{ field *int }

func nilField() *record {
	r := &record{}
	r.field = nil
	return r
}

func nonNilField() *record { return &record{field: new(int)} }

func useNilField() {
	_ = *nilField().field // xfail:fn
}

func useNonNilField() { _ = *nonNilField().field }
