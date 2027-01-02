//  Copyright (c) 2023 Uber Technologies, Inc.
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

// This package tests _single_ package inference. Due to limitations of `analysistest` framework,
// multi-package inference is also tested by running the integration-test drivers over the full
// testdata/src/go.uber.org corpus.

package inference

var dummyBool bool
var dummyInt int

func retsNilable1() *int {
	return nil
}

func retsNilable2() *int {
	if dummyBool {
		return &dummyInt
	}
	return nil
}

func retsNilable3() *int {
	switch dummyInt {
	case dummyInt:
		return retsNilable1()
	case dummyInt:
		return retsNilable2()
	case dummyInt:
		return retsNilable3()
	}
	return &dummyInt
}

func retsNonnil1() *int {
	return &dummyInt
}

func retsNonnil2() *int {
	if dummyBool {
		return &dummyInt
	}
	return &dummyInt
}

func retsNonnil3() *int {
	switch dummyInt {
	case dummyInt:
		return retsNonnil1()
	case dummyInt:
		return retsNonnil2()
	case dummyInt:
		return retsNonnil3()
	}
	return &dummyInt
}

func BlankVarReturn() (_ *int) {
	return
}

func retsNilable4() *int {
	if dummyBool {
		return retsNilable3()
	}
	return retsNilable3()
}

func takesNonnil(x *int) int {
	return *x
}

func takesNilable(x *int) int {
	if x == nil {
		return 0
	}
	return *x
}

func retsAndTakes() {
	switch dummyInt {
	case dummyInt:
		takesNonnil(retsNonnil1())
		takesNonnil(retsNonnil2())
		takesNonnil(retsNonnil3())

		takesNilable(retsNonnil1())
		takesNilable(retsNonnil2())
		takesNilable(retsNonnil3())

		takesNilable(retsNilable1())
		takesNilable(retsNilable2())
		takesNilable(retsNilable3())
		takesNilable(retsNilable4())
	}
}

// Below test checks the working of inference in the presence of annotations
// nonnil(x) nilable(result 0)
func foo(x *int) *int { //want "NONNIL because it is annotated as so"
	print(*x)
	return nil
}

func callFoo() {
	ptr := foo(nil)
	print(*ptr) //want "NILABLE because it is annotated as so"
}

type S struct {
	Field *int
}

func f1() *S {
	s := &S{}
	s.Field = nil
	print(*s.Field) //want "dereferenced"
	return s
}

func f2() *S {
	s := &S{Field: new(int)}
	print(*s.Field) // safe
	return s
}

func f3() {
	s1 := f1()
	// TODO: Error should be reported on the line below. It is currently not reported because of the suppression of
	//  struct field assignment logic that we added until we add object sensitivity for precise handling (issue #339).
	print(*s1.Field) // "dereferenced"

	s2 := f2()
	print(*s2.Field) // safe
}

// Declaration order must not drop either dereference of the same parameter.
// Grouping is disabled for this package, so each consumer location is its own diagnostic.

// The nil argument must also reach the dereference in a second function.
func derefForwarded(q *int) {
	_ = *q //want "(?s)calleeDerefTwiceBeforeCaller.*derefForwarded.*dereferenced"
}

// calleeDerefTwiceBeforeCaller is declared before the caller that passes nil.
func calleeDerefTwiceBeforeCaller(p *int) {
	derefForwarded(p)
	_ = *p //want "(?s)calleeDerefTwiceBeforeCaller.*dereferenced"
	_ = *p //want "(?s)calleeDerefTwiceBeforeCaller.*dereferenced"
}

func callerDerefTwiceBeforeCaller() {
	calleeDerefTwiceBeforeCaller(nil)
}

// callerDerefTwiceAfterCaller is declared before the callee that dereferences its parameter.
func callerDerefTwiceAfterCaller() {
	calleeDerefTwiceAfterCaller(nil)
}

func calleeDerefTwiceAfterCaller(p *int) {
	_ = *p //want "(?s)calleeDerefTwiceAfterCaller.*dereferenced"
	_ = *p //want "(?s)calleeDerefTwiceAfterCaller.*dereferenced"
}

// A parameter only ever passed a nonnil value is not an error at either dereference.
func calleeDerefNonnil(p *int) {
	_ = *p
	_ = *p
}

func callerDerefNonnil() {
	v := 0
	calleeDerefNonnil(&v)
}

// A nil check guards both dereferences, so passing nil is safe.
func calleeDerefGuarded(p *int) {
	if p != nil {
		_ = *p
		_ = *p
	}
}

func callerDerefGuarded() {
	calleeDerefGuarded(nil)
}

// Both wrappers must report the first source of nil, whether the wrapper
// was analyzed before or after the two return paths were discovered.
func beforeSource() *int { return eitherNil() }

func eitherNil() *int {
	if dummyBool {
		return nil
	}
	var other *int
	return other
}

func afterSource() *int { return eitherNil() }

func testNilSource() {
	_ = *beforeSource() //want "literal `nil` returned from `eitherNil"
	_ = *afterSource()  //want "literal `nil` returned from `eitherNil"
}
