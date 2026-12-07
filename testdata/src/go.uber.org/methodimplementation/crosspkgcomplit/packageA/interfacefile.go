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

// Package packageA declares an interface and a struct with a field of that interface type, so that a
// downstream package can initialize the field with a qualified composite literal (`packageA.Holder{...}`).
package packageA

// I is implemented in the downstream package.
type I interface {
	Foo(x *int) *int
}

// Holder has a field of interface type I.
type Holder struct {
	F I
}
