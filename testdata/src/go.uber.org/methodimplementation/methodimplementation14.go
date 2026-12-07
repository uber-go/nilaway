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

/*
This is a test for checking that struct-interface affiliations are captured in composite literals whose
types are elided (i.e., nested composite literals) or are not syntactically a slice, array, or map type
(e.g., named types). In each case, nil flows into the interface method `foo` via its parameter, the
implementing method returns it, and the result of the interface method call is dereferenced.
*/
package methodimplementation

// 1) Nested slice: the inner literal `{&A141{}}` has an elided type.

type I141 interface {
	foo(x *int) *int
}

type A141 struct{}

func (A141) foo(x *int) *int {
	return x
}

func m141() {
	var v [][]I141 = [][]I141{{&A141{}}}
	_ = *(v[0][0].foo(nil)) //want "returned as result"
}

// 2) Nested array: the inner literal `{&A142{}}` has an elided type.

type I142 interface {
	foo(x *int) *int
}

type A142 struct{}

func (A142) foo(x *int) *int {
	return x
}

func m142() {
	v := [2][1]I142{{&A142{}}}
	_ = *(v[0][0].foo(nil)) //want "returned as result"
}

// 3) Map of slices: the map value `{&A143{}}` has an elided type.

type I143 interface {
	foo(x *int) *int
}

type A143 struct{}

func (A143) foo(x *int) *int {
	return x
}

func m143() {
	m := map[string][]I143{"k": {&A143{}}}
	if s, ok := m["k"]; ok && len(s) > 0 {
		_ = *(s[0].foo(nil)) //want "returned as result"
	}
}

// 4) Slice of structs: the struct literal `{f: &A144{}}` has an elided type.

type I144 interface {
	foo(x *int) *int
}

type A144 struct{}

func (A144) foo(x *int) *int {
	return x
}

type S144 struct {
	f I144
}

func m144() {
	ss := []S144{{f: &A144{}}}
	_ = *(ss[0].f.foo(nil)) //want "returned as result"
}

// 5) Slice of struct pointers: the struct literal `{&A145{}}` is an elided `&S145{...}`, initialized
// serially (i.e., without field keys).

type I145 interface {
	foo(x *int) *int
}

type A145 struct{}

func (A145) foo(x *int) *int {
	return x
}

type S145 struct {
	f I145
}

func m145() {
	ss := []*S145{{&A145{}}}
	_ = *(ss[0].f.foo(nil)) //want "returned as result"
}

// 6) Named slice and map types: the literal type is an identifier, not an array or map type.

type I146 interface {
	foo(x *int) *int
}

type A146 struct{}

func (A146) foo(x *int) *int {
	return x
}

type L146 []I146

func m146() {
	l := L146{&A146{}}
	_ = *(l[0].foo(nil)) //want "returned as result"
}

type I146_2 interface {
	foo(x *int) *int
}

type A146_2 struct{}

func (A146_2) foo(x *int) *int {
	return x
}

type M146_2 map[int]I146_2

func m146_2() {
	m := M146_2{0: &A146_2{}}
	if v, ok := m[0]; ok {
		_ = *(v.foo(nil)) //want "returned as result"
	}
}

// 7) Keyed (indexed) slice element: the element is a key-value expression.

type I147 interface {
	foo(x *int) *int
}

type A147 struct{}

func (A147) foo(x *int) *int {
	return x
}

func m147() {
	v := []I147{0: &A147{}}
	_ = *(v[0].foo(nil)) //want "returned as result"
}

// 8) Safe case: the implementing method never returns nil, so no error should be reported even though
// the affiliation is now captured in the nested composite literal.

type I148 interface {
	foo(x *int) *int
}

type A148 struct{}

func (A148) foo(x *int) *int {
	return new(int)
}

func m148() {
	v := [][]I148{{&A148{}}}
	_ = *(v[0][0].foo(nil))
}

// 9) Instantiated generic types: the literal type is an index expression (e.g., `B149[int]`), not an
// identifier, array, or map type. The interface-typed field or element comes from the type argument.

type I149 interface {
	foo(x *int) *int
}

type A149 struct{}

func (A149) foo(x *int) *int {
	return x
}

type B149[T any] struct {
	f T
}

func m149() {
	b := B149[I149]{f: &A149{}}
	_ = *(b.f.foo(nil)) //want "returned as result"
}

type I149_2 interface {
	foo(x *int) *int
}

type A149_2 struct{}

func (A149_2) foo(x *int) *int {
	return x
}

type L149_2[T any] []T

func m149_2() {
	l := L149_2[I149_2]{&A149_2{}}
	_ = *(l[0].foo(nil)) //want "returned as result"
}
