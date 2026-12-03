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

package issue166

// Explicit conversions of nil should preserve its nilness in all three forms.
// https://github.com/uber-go/nilaway/issues/166

type record struct{ field int }
type recordPtr *record

func assignment() {
	var p *record
	p = (*record)(nil)
	_ = p.field // xfail:fn
}

func shortDeclaration() {
	p := (*record)(nil)
	_ = p.field // xfail:fn
}

func namedPointer() {
	p := recordPtr(nil)
	_ = p.field // xfail:fn
}
