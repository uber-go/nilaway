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

/*
These tests check inter-procedural error returns, complementing errorreturn.go with error values
flowing through variables, multiple hops, globals, other packages, and error wrappers.
*/

package errorreturn

import (
	"errors"
	"fmt"

	"go.uber.org/errorreturn/otherPkg"
)

var dummy2 bool

type myErr2 struct {
	msg string
}

func (myErr2) Error() string { return "myErr2 message" }

func retNilErr2() error {
	return nil
}

func retNonNilErr2() error {
	return &myErr2{}
}

func NewError(msg string) error {
	return &myErr2{msg: msg}
}

func NewInternalError(msg string) error {
	return &myErr2{msg: msg}
}

// ***** the below test case checks error return via a function and assigned to a variable *****
func retPtrAndErr2(i int) (*int, error) {
	if dummy2 {
		return nil, retNonNilErr2()
	}
	return &i, retNilErr2()
}

func testLoopErrorGuard() int {
	var value *int
	var err error
	sum := 0
	for i := 0; i < 3; i++ {
		switch i {
		case 0:
			value, err = retPtrAndErr2(0)
		default:
			value, err = retPtrAndErr2(1)
		}
		if err != nil {
			return 0
		}
		sum += *value
	}
	return sum
}

func testLoopErrorGuardWithReassignment() int {
	value := new(int)
	var err error
	sum := 0
	for i := 0; i < 3; i++ {
		if i == 0 {
			value, err = retPtrAndErr2(i)
		} else {
			err = nil
		}
		if err != nil {
			continue
		}
		sum += *value //want "dereferenced"
	}
	return sum
}

func testReplacementKeepsGuard(replace bool) {
	value, err := retPtrAndErr2(1)
	if replace {
		value = new(int)
	}
	if err == nil {
		_ = *value
	}
}

func testLoopResultField() {
	type box struct{ p *int }
	saved := box{new(int)}
	var value box
	var err error
	for i := 0; i < 3; i++ {
		if i == 0 {
			value.p, err = retPtrAndErr2(i)
			saved = value
		} else {
			value.p, err = retPtrAndErr2(i)
			value = saved
		}
		if err == nil {
			_ = *value.p //want "dereferenced"
		}
	}
}

func testLoopResultAlias() {
	saved := new(int)
	value := new(int)
	alias := &value
	var err error
	for i := 0; i < 3; i++ {
		if i == 0 {
			value, err = retPtrAndErr2(i)
			saved = value
		} else {
			value, err = retPtrAndErr2(i)
			*alias = saved
		}
		if err == nil {
			_ = *value //want "dereferenced"
		}
	}
}

func testLoopErrorGuardWithRestoredValue() {
	saved := new(int)
	var value *int
	var err error
	for i := 0; i < 3; i++ {
		if i == 0 {
			value, err = retPtrAndErr2(i)
			saved = value
		} else {
			value, err = retPtrAndErr2(i)
			value = saved
		}
		if err == nil {
			_ = *value //want "dereferenced"
		}
	}
}

func testLoopErrorGuardWithParallelReset() {
	value := new(int)
	var err error
	for i := 0; i < 3; i++ {
		if i == 0 {
			value, err = retPtrAndErr2(i)
		} else {
			saved := value
			value, err = saved, nil
		}
		if err == nil {
			_ = *value //want "dereferenced"
		}
	}
}

func testLoopErrorGuardWithTypeSwitch() {
	value := new(int)
	for i := 0; i < 3; i++ {
		switch err := any(nil).(type) {
		default:
			if i == 0 {
				value, err = retPtrAndErr2(i)
			}
			if err == nil {
				_ = *value //want "dereferenced"
			}
		}
	}
}

func testLoopSavedResultDeclaration() {
	saved := new(int)
	var err error
	for i := 0; i < 3; i++ {
		var value = saved
		if i < 2 {
			value, err = retPtrAndErr2(i)
			if i == 0 {
				saved = value
			}
		}
		if err == nil {
			_ = *value //want "dereferenced"
		}
	}
}

func testLoopFreshResultDeclaration() {
	var err error
	for i := 0; i < 3; i++ {
		var value = new(int)
		if i < 2 {
			value, err = retPtrAndErr2(i)
		}
		if err == nil {
			_ = *value
		}
	}
}

func testLoopErrorGuardWithDeclaration() int {
	value := new(int)
	for i := 0; i < 3; i++ {
		var err error
		if i == 0 {
			value, err = retPtrAndErr2(i)
		}
		if err != nil {
			continue
		}
		_ = *value //want "dereferenced"
	}
	return 0
}

func testLoopErrorGuardWithRangeValue() int {
	value := new(int)
	var i int
	var err error
	errs := []error{nil, nil}
	for i, (err) = range errs {
		if i == 0 {
			value, err = retPtrAndErr2(i)
		}
		if err != nil {
			continue
		}
		_ = *value //want "dereferenced"
	}
	return 0
}

func testLoopErrorGuardWithRangeKey() int {
	value := new(int)
	var err error
	var i int
	errs := map[error]bool{nil: true}
	for i = 0; i < 3; i++ {
		for err = range errs {
			if i == 0 {
				value, err = retPtrAndErr2(i)
			}
			if err != nil {
				continue
			}
			_ = *value //want "dereferenced"
		}
	}
	return 0
}

func testLoopErrorGuardWithAlias() int {
	value := new(int)
	var err error
	alias := &err
	for i := 0; i < 3; i++ {
		if i == 0 {
			value, err = retPtrAndErr2(i)
		} else {
			*alias = nil
		}
		if err == nil {
			return *value //want "dereferenced"
		}
	}
	return 0
}

func testLoopErrorGuardWithCapture() int {
	value := new(int)
	var err error
	reset := func() { err = nil }
	for i := 0; i < 3; i++ {
		if i == 0 {
			value, err = retPtrAndErr2(i)
		} else {
			reset()
		}
		if err == nil {
			return *value //want "dereferenced"
		}
	}
	return 0
}

// same as retPtrAndErr2 but with the return statements swapped. This is to check that the order of return statements
// does not affect the error return analysis
func retPtrAndErr3() (*int, error) {
	if dummy2 {
		return new(int), retNilErr2()
	}
	return nil, retNonNilErr3()
}

// duplicated from retNonNilErr2 to make a fresh instance of the function for supporting the testing of retPtrAndErr3
func retNonNilErr3() error {
	return &myErr2{}
}

func testFuncRet2(i int) (*int, error) {
	var errNil = retNilErr2()
	var errNonNil = retNonNilErr2()
	switch i {
	case 0:
		return nil, errNil // reports error here for result 0 being nil when error is also potentially nil
	case 1:
		return nil, retNilErr2() // reports error here for result 0 being nil when error is also potentially nil
	case 2:
		return nil, errNonNil
	case 3:
		return nil, retNonNilErr2()
	case 4:
		return retPtrAndErr2(0)
	case 5:
		return &i, errNil
	case 6:
		return &i, retNilErr2()
	case 7:
		return &i, errNonNil
	case 8:
		return &i, retNonNilErr2()
	case 9:
		return retPtrAndErr3()
	}
	return &i, nil
}

func calltestFuncRet2() {
	if v, err := testFuncRet2(0); err == nil {
		print(*v) //want "error return in position 1 is not guaranteed to be non-nil through all paths" "error return in position 1 is not guaranteed to be non-nil through all paths"
	}
}

// ***** below test case checks error return through multiple hops and a global error variable declared in the same package *****
var globalErr2 = errors.New("some global error")

func foo5() (*int, error) {
	return foo6()
}

func foo6() (*int, error) {
	return foo7()
}

func foo7() (*int, error) {
	v, err := foo8(1)
	if err != nil {
		return nil, err
	}
	y := *v + 1
	return &y, nil
}

func foo8(i int) (*int, error) {
	if dummy2 {
		return nil, globalErr2
	}
	return &i, nil
}

func callFoo5() {
	if v, err := foo5(); err == nil {
		print(*v)
	}
}

// ***** the below test case checks mixed nilability in the presence of a nil error return expression *****
func retPtrPtrErrInferred(i, j int) (*int, *int, error) {
	var e = retNilErr2()
	switch i {
	case 0:
		return nil, nil, retNonNilErr2()
	case 1:
		// This constrains result 1 to be nilable, because it's returned as nilable without a nonnil error,
		// which conflicts with the usage of the result in callRetPtrPtrErrInferred() below, even after checking
		// for err
		return &i, nil, e
	case 2:
		// Similar case as above, for result 0
		return nil, &j, e
	}
	return &i, &j, nil
}

func callRetPtrPtrErrInferred() {
	a, b, err := retPtrPtrErrInferred(0, 1)
	if err != nil {
		print(err.Error())
	} else {
		// Even with error checking, these are nilable pointers (see retPtrPtrErrInferred above)!
		_, _ = *a, *b //want "error return in position 2 is not guaranteed to be non-nil through all paths" "error return in position 2 is not guaranteed to be non-nil through all paths"
	}
}

// ***** below test cases check when the error returning function and global variable are in another package *****
func testOtherPkg(i int) (*int, error) {
	if i < 0 {
		return nil, otherPkg.GlobalErrorFromOtherPkg
	}
	if i > 100 {
		return nil, otherPkg.RetErr()
	}
	return &i, nil
}

func callTestOtherPkg() {
	if x, err := testOtherPkg(0); err == nil {
		_ = *x
	}
}

// ***** below is a test case with mixed up error usage *****
func launderWrongError(i int) (*int, error) {
	v1, err1 := retPtrAndErr2(i)
	v2, err2 := retPtrAndErr2(i + 1)
	if err1 == nil {
		// v2 being returned without error checking (err2 == nil needs to be checked)
		return v2, err1
	}

	func(...any) {}(v1, err2)

	return &i, nil
}

func checkAndDeref() {
	if x, err := launderWrongError(0); err == nil {
		_ = *x //want "error return in position 1 is not guaranteed to be non-nil through all paths"
	}
}

// ***** below tests error handling logic for mixed nilable (e.g., pointer) and non-nilable (e.g., string) non-error returns *****
func retStrNilErr() (string, *int, error) {
	if dummy2 {
		return "abc", nil, nil
	}
	return "", nil, &myErr2{}
}

func retNilStrErr() (*int, string, error) {
	if dummy2 {
		return nil, "abc", nil
	}
	return nil, "", &myErr2{}
}

func testMixedReturns() {
	if _, x, err := retStrNilErr(); err == nil {
		print(*x) //want "dereferenced"
	}

	if _, x, _ := retStrNilErr(); x != nil {
		print(*x)
	}

	if x, _, err := retNilStrErr(); err == nil {
		print(*x) //want "dereferenced"
	}
}

func testMixedReturnsPassToAnotherFunc() (string, *int, error) {
	return retStrNilErr()
}

func callTestMixedReturnsPassToAnotherFunc() {
	if _, x, err := testMixedReturnsPassToAnotherFunc(); err == nil {
		print(*x) //want "returned from `testMixedReturnsPassToAnotherFunc.*` in position 1"
	}
}

type myPointer *int

func retAliasedNilStrErr() (string, myPointer, error) {
	if dummy2 {
		return "abc", nil, nil
	}
	return "", nil, &myErr2{}
}

func testAliasedMixedReturns() {
	if _, x, err := retAliasedNilStrErr(); err == nil {
		print(*x) //want "dereferenced"
	}

}

// ***** below tests check the handling for "always safe" cases and their variants *****

func retAlwaysNonnilPtrErr(i int) (*int, error) {
	switch i {
	case 0:
		return new(int), &myErr2{}
	case 1:
		return &i, retNonNilErr2()
	case 2:
		return new(int), retNilErr2()
	}
	return new(int), nil
}

func retAlwaysNilPtrErr(i int) (*int, error) {
	switch i {
	case 0:
		return nil, &myErr2{}
	case 1:
		return nil, retNonNilErr2()
	case 2:
		return nil, retNilErr2()
	}
	return nil, nil
}

func retSometimesNilPtrErr(i int) (*int, error) {
	switch i {
	case 0:
		return nil, &myErr2{}
	case 1:
		return nil, retNonNilErr2()
	case 2:
		return new(int), retNilErr2()
	}
	return new(int), nil
}

func testAlwaysSafe(i int) {
	switch i {
	// always safe
	case 0:
		x, _ := retAlwaysNonnilPtrErr(i)
		print(*x)
	case 1:
		if x, err := retAlwaysNonnilPtrErr(i); err != nil {
			print(*x)
		}
	case 2:
		if x, err := retAlwaysNonnilPtrErr(i); err == nil {
			print(*x)
		}
	case 3:
		x, _ := retAlwaysNonnilPtrErr(i)
		y, _ := retAlwaysNonnilPtrErr(i)
		print(*x)
		print(*y)
	case 4:
		x, errx := retAlwaysNonnilPtrErr(i)
		y, erry := retAlwaysNonnilPtrErr(i)

		if erry == nil {
			print(*x)
		}
		if errx == nil {
			print(*y)
		}

	// always unsafe
	case 5:
		x, _ := retAlwaysNilPtrErr(i)
		print(*x) //want "dereferenced"
	case 6:
		if x, err := retAlwaysNilPtrErr(i); err == nil {
			print(*x) //want "dereferenced"
		}

	// conditionally safe
	case 7:
		x, _ := retSometimesNilPtrErr(i)
		print(*x) //want "dereferenced"
	case 8:
		if x, err := retSometimesNilPtrErr(i); err == nil {
			print(*x)
		}
	}
}

// An immediately invoked closure can change the value returned alongside an error (#637).
func retAfterClosure() (*S, error) {
	x := &S{}
	func() { x = nil }()
	return x, errors.New("failed")
}

func retAfterStoredClosure() (*S, error) {
	x := &S{}
	clearX := func() { x = nil }
	clearX()
	return x, errors.New("failed")
}

func retAfterClosureReassign() (*S, error) {
	var x *S
	func() {
		x = nil
		x = &S{}
	}()
	defer func() { x = nil }() // The return expression is evaluated before the defer.
	return x, errors.New("failed")
}

// With a named result a defer can replace even an explicitly returned value.
func retDeferredNil() (out *S, err error) {
	var x *S
	func() { x = &S{} }()
	defer func() { out = nil }()
	return x, errors.New("failed")
}

func retDeferredNonNil() (out *S, err error) {
	out = &S{}
	func() { out = nil }()
	defer func() { out = &S{} }()
	return out, nil
}

func testClosureReturns() {
	x, _ := retAfterClosure()
	_ = x.f //want "result 0 of `retAfterClosure.*` lacking guarding"

	z, _ := retAfterStoredClosure()
	_ = z.f //want "result 0 of `retAfterStoredClosure.*` lacking guarding"

	y, _ := retAfterClosureReassign()
	_ = y.f

	a, _ := retDeferredNil()
	_ = a.f //want "result 0 of `retDeferredNil.*` lacking guarding"

	// A deferred write prevents inferring that the result is always safe.
	// On success, the caller sees the value restored by the defer.
	if b, err := retDeferredNonNil(); err == nil {
		_ = b.f
	}
}

type numbers []int

func (n *numbers) clear() { *n = nil }
func (n numbers) logLen() { print(len(n)) }

// The deferred call takes &out implicitly and clears the result after the return assignment (#636).
func retDeferredMethod() (out numbers, err error) {
	defer out.clear()
	return numbers{1}, errors.New("failed")
}

func retDeferredMethodValue() (out, kept numbers, err error) {
	clearOut := out.clear
	defer clearOut()
	defer kept.logLen() // A value receiver captures a copy.
	return numbers{1}, numbers{2}, errors.New("failed")
}

func testDeferredMethodReturns() {
	x, _ := retDeferredMethod()
	_ = x[0] //want "result 0 of `retDeferredMethod.*` lacking guarding"

	y, z, _ := retDeferredMethodValue()
	_ = y[0] //want "result 0 of `retDeferredMethodValue.*` lacking guarding"
	_ = z[0]
}

func testClosureAssignments() {
	var zero *S
	x := &S{}
	set := func() { x = zero }
	_ = x.f // Defining the closure doesn't run it.
	{
		x := &S{}
		set()
		_ = x.f // The call writes the outer x.
	}
	_ = x.f //want "unassigned variable `zero`"

	set = func() { x = &S{} }
	set()
	_ = x.f
}

func testRepeatedClosureWrites() {
	var x, y, zero *S
	src := &S{}
	reset := func() {
		x = src
		y = zero
	}
	reset()
	_ = x.f
	_ = y.f //want "unassigned variable `zero`"

	// The same assignments must use the captures' values at the second call.
	src, zero = nil, &S{}
	reset()
	_ = x.f //want "accessed field"
	_ = y.f
}

func testOverwrittenClosureWrite() {
	var s *S
	var x *int
	read := func() { x = s.f } //want "unassigned variable `s`"
	read()
	x = new(int) // Overwriting x doesn't prevent the dereference in read.
	_ = *x
}

func testNestedClosureWrite() {
	var p *int
	var n int
	f := func() {
		p = new(int)
		n = func() int {
			p = nil
			return 0
		}()
	}
	f()
	_ = *p //want "dereferenced"
	_ = n
}

func testStoredClosureWriteOnRHS() {
	var p *int
	var n int
	clearP := func() int {
		p = nil
		return 0
	}
	func() {
		p = new(int)
		n = clearP()
	}()
	_ = *p //want "dereferenced"
	_ = n
}

func clearThroughPointer(ptr **int) int {
	*ptr = nil
	return 0
}

func testNestedClosureWriteThroughArgument() {
	var p *int
	var n int
	func() {
		p = new(int)
		n = clearThroughPointer(&p)
	}()
	_ = *p //want "dereferenced"
	_ = n
}

func testClosureHelperWithCapturedAlias() {
	var p *int
	var n int
	ptr := &p
	func() {
		p = new(int)
		n = clearThroughPointer(ptr)
	}()
	_ = *p //want "dereferenced"
	_ = n
}

type resetHolder struct{ reset func() }

func invokeReset(h resetHolder) int {
	h.reset()
	return 0
}

func testClosureHelperWithCapturedCallback() {
	var p *int
	var n int
	h := resetHolder{reset: func() { p = nil }}
	func() {
		p = new(int)
		n = invokeReset(h)
	}()
	_ = *p //want "dereferenced"
	_ = n
}

func testClosureHelperWithInlineCallback() {
	var p *int
	var n int
	func() {
		p = new(int)
		n = invokeReset(resetHolder{reset: func() { p = nil }})
	}()
	_ = *p //want "dereferenced"
	_ = n
}

func invokeCallback(cb func()) int {
	cb()
	return 0
}

func testClosureHelperWithReturnedCallback() {
	var p *int
	var n int
	func() {
		p = new(int)
		n = invokeCallback(func() func() {
			return func() { p = nil }
		}())
	}()
	_ = *p //want "dereferenced"
	_ = n
}

func testClosureHelperWithReturnedAddress() {
	var p *int
	var n int
	ptr := func() **int { return &p }()
	func() {
		p = new(int)
		n = clearThroughPointer(ptr)
	}()
	_ = *p //want "dereferenced"
	_ = n
}

func testClosureHelperWithReturnedFieldWrite() {
	var p *S
	var n int
	func() {
		p = &S{f: new(int)}
		n = invokeCallback(func() func() {
			return func() { p.f = nil }
		}())
	}()
	_ = *p.f //want "accessed field"
	_ = n
}

func testNestedClosureFieldWrite() {
	var p *S
	var n int
	func() {
		p = &S{f: new(int)}
		n = func() int {
			return func() int {
				p.f = nil
				return 0
			}()
		}()
	}()
	_ = *p.f //want "accessed field"
	_ = n
}

func testClosureWithMutatingBuiltins() {
	var s, t []*int
	var n int
	func() {
		s = []*int{new(int)}
		n = func() int { clear(s); return 0 }()
	}()
	_ = *s[0] //want "sliced into"

	func() {
		t = []*int{new(int)}
		n = copy(t, []*int{nil})
	}()
	_ = *t[0] //want "sliced into"
	_ = n
}

func (s *S) resetField() int {
	s.f = nil
	return 0
}

func resetField(s *S) int { return s.resetField() }
func readField(s *S) *int { return s.f }

func testClosureWithHelperCalls() {
	var p, q *S
	var f *int
	var n int
	func() {
		p = &S{f: new(int)}
		n = resetField(p)
	}()
	_ = *p.f //want "accessed field"

	func() {
		q = &S{f: new(int)}
		f = readField(q)
	}()
	_ = *q.f
	_ = *f

	// The field can also be read back through a second helper.
	var result *int
	s := &S{f: new(int)}
	func() {
		n = resetField(s)
		result = readField(s)
	}()
	_ = *result //want "dereferenced"
	_ = n
}

func testClosureWithSliceReads() {
	var s []*int
	var n int
	func() {
		s = append(s, new(int))
		n = func() int { return len(s) }()
	}()
	_ = *s[0]
	_ = n
}

// A different slice header can still refer to the same backing array.
func testClosureWithAliasedAppend() {
	var s, t []*int
	func() {
		s = []*int{new(int)}
		t = s[:0]
		t = append(t, nil)
	}()
	_ = *s[0] //want "sliced into"
}

type callbackHolder[F ~func()] struct{ cb F }

func invokeHeld[F ~func()](h callbackHolder[F]) int { return invokeFunc(h.cb) }

func invokeFunc[F ~func()](cb F) int {
	cb()
	return 0
}

func testClosureWithGenericCallback() {
	var p *int
	var n int
	func() {
		p = new(int)
		n = invokeHeld(callbackHolder[func()]{func() { p = nil }})
	}()
	_ = *p //want "dereferenced"
	_ = n
}

func testClosureWithEscapingCallback() {
	var p *int
	var cb func()
	func() {
		p = new(int)
		cb = func() { p = nil }
	}()
	cb()
	_ = *p //want "dereferenced"
}

func testClosureWithCopiedCallback() {
	var p *int
	var cb func()
	reset := func() { p = nil }
	func() {
		p = new(int)
		cb = reset
	}()
	cb()
	_ = *p //want "dereferenced"
}

func testClosureWithReadOnlyCallbackValue() {
	var p *int
	var cb func()
	func() {
		p = new(int)
		cb = func() { _ = *p }
	}()
	cb()
	_ = *p
}

func testNestedClosureLocalArray() {
	var p *int
	var n int
	func() {
		p = new(int)
		n = func() int {
			values := [2]int{*p, 0}
			return values[0]
		}()
	}()
	_ = *p
	_ = n
}

func testClosureHelperWithReadOnlyCallback() {
	var p *int
	var n int
	func() {
		p = new(int)
		n = invokeCallback(func() func() {
			read := func() func() { return func() { _ = *p } }
			_ = read()
			return read()
		}())
	}()
	_ = *p
	_ = n
}

func readPointer(p *int) int { return *p }

func testClosureHelperWithDirectSibling() {
	var p *int
	var n int
	clearP := func() { p = nil }
	func() {
		p = new(int)
		n = readPointer(p)
	}()
	_ = *p // clearP is not passed to readPointer.
	clearP()
	_ = n
}

func testNestedClosureWriteThroughAlias() {
	var p *int
	var n int
	ptr := &p
	func() {
		p = new(int)
		n = func() int {
			*ptr = nil
			return 0
		}()
	}()
	_ = *p //want "dereferenced"
	_ = n
}

func testNestedClosureWriteThroughCallback() {
	var p *int
	var n int
	clearP := func() { p = nil }
	func() {
		p = new(int)
		n = func(cb any) int {
			cb.(func())()
			return 0
		}(clearP)
	}()
	_ = *p //want "dereferenced"
	_ = n
}

func testReadOnlyClosureOnRHS(msg string) {
	var p *int
	var err error
	func() {
		p = new(int)
		err = func() error {
			if *p == len(msg) {
				return NewError(msg)
			}
			return nil
		}()
	}()
	_ = *p
	_ = err
}

func testClosureAfterReceive(done <-chan struct{}) {
	var p *int
	set := func() { p = new(int) }
	<-done
	set()
	_ = *p
}

func testClosureWithIndirectWrite() {
	var p *int
	ptr := &p
	func() {
		p = new(int)
		*ptr = nil
	}()
	_ = *p //want "dereferenced"
}

func testUnresolvedClosure(cond bool) {
	var x *S
	set := func() { x = &S{} }
	if cond {
		set = func() { x = nil }
	}
	set()
	_ = x.f //want "accessed field"
}

func testAsyncClosure() {
	var x *S
	go func() { x = &S{} }()
	_ = x.f //want "unassigned variable `x`"
}

func testClosureInvalidatesGuard(i int) {
	x, err := retSometimesNilPtrErr(i)
	clearErr := func() { err = nil }
	clearErr()
	if err == nil {
		_ = *x //want "dereferenced"
	}
}

func testRepeatedClosureGuards(i int) {
	x := new(int)
	var err error
	load := func() { x, err = retSometimesNilPtrErr(i) }
	load()
	if err == nil {
		_ = *x
	}
	load()
	if err == nil {
		_ = *x
	}
}

// Test always safe through multiple hops. Currently, we support only immediate function call for "always safe" tracking.
// Hence, the below cases are expected to report errors.
// TODO: add support for multiple hops to address the false positives

func m1() (*int, error) {
	return m2()
}

func m2() (*int, error) {
	v, err := m3()
	if err != nil {
		// makes non-error return always non-nil
		return new(int), err
	}
	y := *v + 1
	return &y, nil
}

func m3() (*int, error) {
	if dummy2 {
		return nil, &myErr2{}
	}
	return new(int), nil
}

type S struct {
	f *int
}

func f1(i int) (*int, error) {
	switch i {
	case 0:
		// direct non-nil non-error return value
		return new(int), &myErr2{}
	case 1:
		s := &S{f: new(int)}
		// indirect non-nil non-error return value via a field read
		return s.f, nil
	case 2:
	}
	// indirect non-nil non-error return value via a function return
	return retAlwaysNonnilPtrErr(i)
}

func testAlwaysSafeMultipleHops() {
	// TODO: call to m1() should be reported as always safe. This is a false positive since currently we are limiting the
	//  "always safe" tracking to only immediate function call, not chained error returning function calls.
	v1, _ := m1()
	print(*v1) //want "dereferenced"

	// TODO: call to f1() should be reported as always safe. This is a false positive since currently we are limiting the
	// analysis of "return statements" to only the directly determinable cases (e.g., new(int), &S{}, NegativeNilCheck), not through multiple hops.
	v2, _ := f1(0)
	print(*v2) //want "dereferenced"
}

func testErrorWrapper1() (*int, error) {
	err := &myErr2{}
	if err != nil {
		return nil, Wrapf(err)
	}
	return new(int), nil
}

func testErrorWrapper2() (*int, error) {
	err := &myErr2{}
	if err == nil {
		return nil, Wrapf(errors.New("some error"))
	}
	return new(int), nil
}

type Fields map[string]interface{}
type WrappedErr interface {
	Error() string
	WithFields(Fields) WrappedErr
}

type wrapped struct {
	cause  error
	msg    string
	fields Fields
}

func (w *wrapped) Error() string {
	return w.msg + ": " + w.cause.Error()
}

func (w *wrapped) WithFields(fields Fields) WrappedErr {
	for k, v := range fields {
		w.fields[k] = v
	}
	return w
}

func Wrap(err error, msg string) WrappedErr {
	if err == nil {
		return nil
	}

	return &wrapped{
		msg:   msg,
		cause: err,
	}
}

func GetFirstErr(errs ...error) error {
	if len(errs) == 0 {
		return fmt.Errorf("GetFirstErr called with no errors")
	}
	return errs[0]
}

func GetFirstErrArr(errs [2]error) error {
	return errs[0]
}

func GetErrPtr(e *error) error {
	if e == nil {
		return fmt.Errorf("GetErrPtr called with nil error")
	}
	return *e
}

// named type of error
type myError error

func GetErrNamedType(e myError) myError {
	if e == nil {
		return nil
	}
	return e
}

func testErrorWrapper3() (*int, error) {
	if dummy2 {
		err := &myErr2{}
		return nil, Wrap(err, "test error")
	}
	return new(int), nil
}

func testErrorWrapper4() (*int, error) {
	if dummy2 {
		err := &myErr2{}
		return nil, Wrap(err, "test error").WithFields(Fields{"key": "value"})
	}
	return new(int), nil
}

func testErrorWrapper5() error {
	for i := 0; i < 10; i++ {
		if i == 5 {
			err := &myErr2{}
			return Wrap(err, "test error").WithFields(Fields{"key": "value"})
		}
	}
	return &myErr2{}
}

func testErrorWrapper6() (*int, error) {
	if dummy2 {
		err := &myErr2{}
		return nil, Wrap(Wrap(Wrap(err, "test error"), "test error"), "test error").WithFields(nil)
	}
	return new(int), nil
}

func testErrorWrapper7() (*int, error) {
	if dummy2 {
		return nil, Wrapf(Wrapf(Wrapf(&myErr2{})))
	}
	return new(int), nil
}

// testErrorWrapper8 is the cross-package twin of testErrorWrapper7: it uses an error wrapper
// defined in another package (otherPkg) to check that the error wrapper heuristic also works
// across package boundaries (via the facts mechanism).
func testErrorWrapper8() (*int, error) {
	if dummy2 {
		return nil, otherPkg.Wrapf(otherPkg.Wrapf(otherPkg.Wrapf(&myErr2{})))
	}
	return new(int), nil
}

func testErrorWrapper9() (*int, error) {
	if dummy2 {
		w := &wrapped{cause: &myErr2{}}
		return nil, w.cause
	}
	return new(int), nil
}

func testErrorWrapper10() (*int, error) {
	if dummy2 {
		return nil, Wrap(new(wrapped), "some message").WithFields(Fields{"key": "value"})
	}
	return new(int), nil
}

func consume(any) {}

func callTestErrorWrapper(i int) {
	switch i {
	case 1:
		x, err := testErrorWrapper1()
		if err != nil {
			return
		}
		_ = *x

	case 2:
		x, err := testErrorWrapper2()
		if err != nil {
			return
		}
		_ = *x

	case 3:
		x, err := testErrorWrapper3()
		if err != nil {
			return
		}
		_ = *x

	case 4:
		x, err := testErrorWrapper4()
		if err != nil {
			return
		}
		_ = *x

	case 5:
		err := &myErr2{}
		consume(Wrap(err, "test error").WithFields(Fields{"key": "value"}).Error())

	case 6:
		err := testErrorWrapper5()
		print(err.Error())

	case 7:
		var errs []error
		err := &myErr2{}
		errs = append(errs, err)
		consume(GetFirstErr(errs...).Error())

	case 8:
		errs := [2]error{&myErr2{}, nil}
		consume(GetFirstErrArr(errs).Error())

	case 9:
		x, err := testErrorWrapper6()
		if err != nil {
			return
		}
		_ = *x

	case 10:
		x, err := testErrorWrapper7()
		if err != nil {
			return
		}
		_ = *x

	case 11:
		x, err := testErrorWrapper8()
		if err != nil {
			return
		}
		_ = *x

	case 12:
		x, err := testErrorWrapper9()
		if err != nil {
			return
		}
		_ = *x

	case 13:
		var err error
		err = &myErr2{}
		ptrToErr := &err
		consume(GetErrPtr(ptrToErr).Error())

	case 14:
		m := &myErr2{}
		consume(GetErrNamedType(m).Error())

	case 15:
		x, err := testErrorWrapper10()
		if err != nil {
			return
		}
		_ = *x
	}
}

// The below test checks for error returning functions that are named anonymous functions.
// Note that until we make anonymous function support mainstream, we resort to suppressing the errors, which means
// we don't report false positives, but we also don't report true positives.
// TODO: remove this test once we have support for anonymous functions since similar, but more comprehensive tests are in the testdata/src/anonymousfunction directory.
func testNamedAnonErrReturningFunc(i int) {
	f1 := func() (*int, error) {
		if dummy2 {
			return nil, &myErr2{}
		}
		return new(int), nil
	}

	f2 := func() (*int, error) {
		if dummy2 {
			return new(int), &myErr2{}
		}
		return new(int), nil
	}

	f3 := func() (*int, error) {
		if dummy2 {
			return nil, &myErr2{}
		}
		return nil, nil
	}

	switch i {
	case 1:
		x, err := f1()
		if err != nil {
			return
		}
		_ = *x

	case 2:
		if x2, err2 := f1(); err2 != nil {
			// error expected, but a false negative for the reason explained above
			_ = *x2
		}

	case 3:
		x, err := f2()
		if err != nil {
			// safe since f2() always returns a non-nil value
			_ = *x
		}

	case 4:
		x, err := f3()
		if err != nil {
			return
		}
		// false negative: unsafe since f3() always returns a nil value
		_ = *x
	}
}

// The below test checks for error returning functions that are unnamed anonymous functions.
// Note that until we make anonymous function support mainstream, we resort to suppressing the errors, which means
// we don't report false positives, but we also don't report true positives.
// TODO: remove this test once we have support for anonymous functions since similar, but more comprehensive tests are in the testdata/src/anonymousfunction directory.
func testUnnamedAnonErrReturningFunc(i int) {
	switch i {
	case 1:
		x, err := func() (*int, error) {
			if dummy2 {
				return nil, &myErr2{}
			}
			return new(int), nil
		}()
		if err != nil {
			return
		}
		_ = *x

	case 2:
		if x2, err2 := func() (*int, error) {
			if dummy2 {
				return nil, &myErr2{}
			}
			return new(int), nil
		}(); err2 != nil {
			// error expected, but a false negative for the reason explained above
			_ = *x2
		}

	case 3:
		x, err := func() (*int, error) {
			if dummy2 {
				return new(int), &myErr2{}
			}
			return new(int), nil
		}()
		if err != nil {
			// safe since f2() always returns a non-nil value
			_ = *x
		}

	case 4:
		x, err := func() (*int, error) {
			if dummy2 {
				return nil, &myErr2{}
			}
			return nil, nil
		}()
		if err != nil {
			return
		}
		// false negative: unsafe since the anonymous function always returns a nil value
		_ = *x
	}
}

// The below test checks for error returning functions that are type aliases.
// Note that until we implement complete support for type aliases, we resort to suppressing the errors, which means
// we don't report false positives, but we also don't report true positives.

type MyErrRetFunc = func() (*int, error)

func callTypeAliasFunc(f MyErrRetFunc) {
	x, err := f()
	if err != nil {
		return
	}
	_ = *x
}

// Converting to MyErrRetFunc yields one function value, not the two
// results of calling it. NilAway should analyze the conversion without panicking.
func convertToTypeAliasFunc() {
	var fn any = MyErrRetFunc(func() (*int, error) { return nil, nil })
	_ = fn
}

func namedRetPtrAndErr() (*int, error) {
	if dummy2 {
		return nil, &myErr2{}
	}
	return new(int), nil
}

func namedRetPtrAndErrAlwaysSafe() (*int, error) {
	if dummy2 {
		return new(int), &myErr2{}
	}
	return new(int), nil
}

func namedRetPtrAndErrAlwaysUnsafe() (*int, error) {
	return nil, nil
}

func testTypeAliasErrReturningFunc(i int) {
	switch i {
	case 1:
		callTypeAliasFunc(namedRetPtrAndErr)

	case 2:
		callTypeAliasFunc(namedRetPtrAndErrAlwaysSafe)

	case 3:
		// TODO: this is a false negative since the function always returns a nil value.
		callTypeAliasFunc(namedRetPtrAndErrAlwaysUnsafe)

	case 4:
		callTypeAliasFunc(func() (*int, error) {
			if dummy2 {
				return nil, &myErr2{}
			}
			return new(int), nil
		})

	case 5:
		callTypeAliasFunc(func() (*int, error) {
			if dummy2 {
				return new(int), &myErr2{}
			}
			return new(int), nil
		})

	case 6:
		// TODO: this is a false negative since the function always returns a nil value.
		callTypeAliasFunc(func() (*int, error) {
			return nil, nil
		})
	}
}

type inferredA struct {
	f func() (*int, error)
}

func newAConditional() *inferredA {
	return &inferredA{
		f: func() (*int, error) {
			if dummy2 {
				return nil, &myErr2{}
			}
			return new(int), nil
		},
	}
}

func newAAlwaysSafe() *inferredA {
	return &inferredA{
		f: func() (*int, error) {
			if dummy2 {
				return new(int), &myErr2{}
			}
			return new(int), nil
		},
	}
}

func newAAlwaysUnsafe() *inferredA {
	return &inferredA{
		f: func() (*int, error) {
			return nil, nil
		},
	}
}

func functionValueAsParam(f func() (*int, error)) {
	v, err := f()
	if err != nil {
		return
	}
	_ = *v
}

func testFunctionValue(i int) {
	switch i {
	case 1:
		a := newAConditional()
		v, err := a.f()
		if err != nil {
			return
		}
		_ = *v

	case 2:
		a := newAAlwaysSafe()
		v, err := a.f()
		if err != nil {
			return
		}
		_ = *v

	case 3:
		a := newAAlwaysUnsafe()
		v, err := a.f()
		if err != nil {
			return
		}
		// TODO: this is a false negative since the function always returns a nil value.
		_ = *v

	case 4:
		functionValueAsParam(func() (*int, error) {
			if dummy2 {
				return nil, &myErr2{}
			}
			return new(int), nil
		})

	case 5:
		functionValueAsParam(func() (*int, error) {
			if dummy2 {
				return new(int), &myErr2{}
			}
			return new(int), nil
		})

	case 6:
		// TODO: this is a false negative since the function always returns a nil value.
		functionValueAsParam(func() (*int, error) {
			return nil, nil
		})
	}
}

// checkError is a function that follows the same pattern as foo.
func checkError(ptr *int, err error) (*int, error) {
	if err != nil {
		return nil, err
	}
	return ptr, nil
}

func TestDirectPassingOfErrorReturningFunc() {
	ptr, err := checkError(retPtrAndErr2(0))
	if err != nil {
		return
	}
	print(*ptr) // safe
}

type Value[T any] struct {
	value T
	err   error
}

func (v Value[T]) Get() (T, error) {
	return v.value, v.err
}

type V struct{}

func retV() (V, error) {
	return V{}, &myErr2{}
}

func retInt() (int, error) {
	return 42, &myErr2{}
}

func TestAssignmentToNonPointerTypes(i int, v Value[V]) {
	switch i {
	case 1:
		var sum *V
		if a, err := v.Get(); err == nil {
			sum = &a
			_ = *sum
		}

	case 2:
		var sum *V
		if a, err := v.Get(); err == nil {
			_ = &a
			_ = *sum //want "dereferenced"
		}

	case 3:
		var sum1, sum2 *V
		if a, err := v.Get(); err == nil {
			sum1 = &a
			_ = *sum1
			_ = *sum2 //want "dereferenced"
		}

	case 4:
		var sum *V
		if a, err := retV(); err == nil {
			sum = &a
			_ = *sum
		}

	case 5:
		var sum *V
		if a, err := retV(); err == nil {
			_ = &a
			_ = *sum //want "dereferenced"
		}

	case 6:
		var sum1, sum2 *V
		if a, err := retV(); err == nil {
			sum1 = &a
			_ = *sum1
			_ = *sum2 //want "dereferenced"
		}

	case 7:
		var sum *int
		if a, err := retInt(); err == nil {
			sum = &a
			_ = *sum
		}

	case 8:
		var sum *int
		if a, err := retInt(); err == nil {
			_ = &a
			_ = *sum //want "dereferenced"
		}

	case 9:
		var sum *V
		a, _ := retV()
		sum = &a
		_ = *sum

	case 10:
		var sum *V
		if a, err := retV(); err != nil {
			sum = &a
			_ = *sum
		}
	}
}

// Test generic error returning functions
// TODO: Note that currently we do not support generics in NilAway. Hence, the below cases are expected to not report
//  errors since we have put a suppresion in place for generic rich-check-effect functions' error reporting.

func GenericFunc[T any]() (*T, error) {
	var resp T
	if dummy2 {
		return nil, &myErr2{}
	}
	return &resp, nil
}

func GenericFuncAlwaysSafe[T any]() (*T, error) {
	var resp T
	return &resp, &myErr2{}
}

func GenericFuncAlwaysUnsafe[T any]() (*T, error) {
	return nil, nil
}

func TestGenericFunc(s string) {
	switch s {
	case "conditionally safe":
		v, err := GenericFunc[int]()
		if err != nil {
			return
		}
		print(*v)

	case "conditionally unsafe":
		if v, err := GenericFunc[int](); err != nil {
			// TODO: This is a false negative since we do not support generics yet.
			print(*v) // "dereferenced"
		}

	case "always safe":
		v, err := GenericFuncAlwaysSafe[int]()
		if err != nil {
			return
		}
		print(*v)

	case "always unsafe":
		if v, err := GenericFuncAlwaysUnsafe[int](); err == nil {
			// TODO: This is a false negative since we do not support generics yet.
			print(*v) // "dereferenced"
		}
	}
}

func retPtrErrForNewInternalErrorLitString() (*int, error) {
	resp, err := retPtrAndErr3()
	if err != nil {
		return nil, NewInternalError("some other error")
	}
	return resp, nil
}

func retPtrErrForNewInternalErrorCallExpr() (*int, error) {
	resp, err := retPtrAndErr3()
	if err != nil {
		return nil, NewInternalError(err.Error())
	}
	return resp, nil
}

func retPtrErrForNewErrorLitString() (*int, error) {
	resp, err := retPtrAndErr3()
	if err != nil {
		return nil, NewError("some other error")
	}
	return resp, nil
}

func retPtrErrWrappedNewErrorUnsafe() (*int, error) {
	resp, err := retPtrAndErr3()
	return resp, Wrapf(Wrapf(Wrapf(NewError(err.Error())))) //want "called `Error"
}

func retPtrErrWrappedNewErrorSafe() (*int, error) {
	resp, err := retPtrAndErr3()
	if err != nil {
		return resp, Wrapf(Wrapf(Wrapf(NewError(err.Error()))))
	}
	return resp, nil
}

func retPtrErrUnwrap() (*int, error) {
	resp, err := retPtrAndErr3()
	if err != nil {
		return resp, NewError(errors.Unwrap(err).Error())
	}
	return resp, nil
}

func TestNewError(s string) {
	switch s {
	case "NewInternalError with literal string message":
		resp, err := retPtrErrForNewInternalErrorLitString()
		if err != nil {
			return
		}
		_ = *resp

	case "NewInternalError with err.Error()":
		resp, err := retPtrErrForNewInternalErrorCallExpr()
		if err != nil {
			return
		}
		_ = *resp

	case "NewError with literal string message":
		resp, err := retPtrErrForNewErrorLitString()
		if err != nil {
			return
		}
		_ = *resp

	case "wrapped error with NewError, unsafe":
		resp, err := retPtrErrWrappedNewErrorUnsafe()
		if err != nil {
			return
		}
		_ = *resp

	case "wrapped error with NewError, safe":
		resp, err := retPtrErrWrappedNewErrorSafe()
		if err != nil {
			return
		}
		_ = *resp

	case "errors.Unwrap with NewError":
		resp, err := retPtrErrUnwrap()
		if err != nil {
			return
		}
		_ = *resp
	}
}
