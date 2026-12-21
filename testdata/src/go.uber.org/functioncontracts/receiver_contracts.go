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

// This file tests contract(nonnil->nonnil) inferred for methods over their pointer receiver.
// See https://github.com/uber-go/nilaway/issues/284.

package functioncontracts

type myInt int

func (m *myInt) foo() *myInt {
	if m == nil {
		return nil
	}
	return m
}

// An addressable value calling a pointer method is implicitly `(&m).foo()`, so the receiver is
// nonnil and so is the result.
func testRecvImplicitAddr(m myInt) {
	v := m.foo()
	_ = *v
}

func testRecvExplicitAddr(m myInt) {
	v := (&m).foo()
	_ = *v
}

func testRecvNonnilPtr() {
	p := new(myInt)
	v := p.foo()
	_ = *v
}

func testRecvNilPtr() {
	var p *myInt
	v := p.foo()
	_ = *v // want "result 0 of `foo\\(\\)`.* dereferenced"
}

func testRecvGuarded(p *myInt) {
	if p.foo() != nil {
		_ = *p.foo()
	}
}

func testRecvMethodExpr(m myInt) {
	v := (*myInt).foo(&m)
	_ = *v
}

func testRecvMethodExprNil() {
	v := (*myInt).foo(nil)
	_ = *v // want "result 0 of `foo\\(\\)`.* dereferenced"
}

// A nil receiver must still flow into the method body.
func (m *myInt) bar() *myInt {
	_ = *m // want "read by method receiver `m` dereferenced"
	return m
}

func testRecvNilIntoMethod() {
	var p *myInt
	v := p.bar()
	_ = *v // want "result 0 of `bar\\(\\)`.* dereferenced"
}

// For a promoted method, the receiver is the embedded field rather than `w`, so the contract is not
// applied at the call site.
type wrapper struct {
	*myInt
}

func testRecvPromoted() {
	w := wrapper{}
	v := w.foo()
	_ = *v // want "result 0 of `foo\\(\\)`.* dereferenced"
}

// A pointer calling a value method passes the value it points to, not the pointer, so the contract
// is not applied: `p` is nonnil here, but `*p` is a nil slice, and so is the result.
type myInts []int

func (s myInts) same() myInts {
	if s == nil {
		return nil
	}
	return s
}

func testValueRecvViaPtr() {
	p := new(myInts)
	v := p.same()
	_ = v[0] // want "result 0 of `same\\(\\)`"
}

func testValueRecvViaPtrMethodExpr() {
	p := new(myInts)
	v := (*myInts).same(p)
	_ = v[0] // want "result 0 of `same\\(\\)`"
}

// Only a single contract(nonnil -> nonnil) is applied at call sites (see
// findCallsToContractedFunctions). Any other written contract leaves the call reading the shared
// return site, which is nilable here.
// contract(nonnil -> false)
func (m *myInt) writtenOtherContract() *myInt {
	if m == nil {
		return nil
	}
	return m
}

func testRecvWrittenOtherContract() {
	var p *myInt
	_ = *p.writtenOtherContract() // want "result 0 of `writtenOtherContract\\(\\)`.* dereferenced"
}

// In a call chain, every call starts at the same position, so the call sites below must be told
// apart by their left parentheses. Otherwise the nilable receiver of the outer `id()` (the result
// of `next()`) is mixed up with the nonnil receiver `n` of the inner `id()`.
type node struct {
	f *node
}

func (n *node) id() *node {
	if n == nil {
		return nil
	}
	return n
}

// next reads a field of its receiver, so the receiver must be nonnil, and it may return nil.
func (n *node) next() *node {
	if n.f == nil {
		return nil
	}
	return n.f
}

func testRecvChain() {
	n := &node{}
	_ = n.id().next().id()
}

// The same applies to the result sites of a method with a contract about its parameter: the
// result of the inner `withParam(new(int))` is nonnil, while that of the outer `withParam(nil)` is
// nilable.
func (n *node) withParam(p *int) *node {
	_ = n.f
	if p == nil {
		return nil
	}
	return &node{}
}

func testParamChain() {
	n := &node{}
	_ = n.withParam(new(int)).withParam(nil)
}

// `s.self()` is `(&s).self()`, and `&s` is never nil, even if the slice `s` is.
type mySlice []int

func (s *mySlice) self() *mySlice {
	if s == nil {
		return nil
	}
	return s
}

func testRecvImplicitAddrNilableType() {
	var s mySlice
	v := s.self()
	_ = *v
}

func testRecvExplicitAddrNilableType() {
	var s mySlice
	v := (&s).self()
	_ = *v
}

// The receiver `w.s` is `&w.s`, which is nonnil, but reading `w.s` still needs a nonnil `w`.
type sliceHolder struct {
	s mySlice
}

func testRecvImplicitAddrField() {
	var w *sliceHolder
	v := w.s.self() // want "accessed field `s`"
	_ = *v
}

func testRecvImplicitAddrNilablePtr() {
	var s *mySlice
	v := s.self()
	_ = *v // want "result 0 of `self\\(\\)`.* dereferenced"
}

// A receiver field can determine whether a method returns its receiver or nil (issue #599).
type element struct {
	ptr, other bool
	x          int
}

func (t *element) Elem() *element {
	if t.ptr {
		return t
	}
	return nil
}

func testGuardedElem(t *element) int {
	if !t.ptr {
		return 0
	}
	return t.Elem().x
}

func testUnguardedElem(t *element) int {
	return t.Elem().x // want "result 0 of `Elem\\(\\)` accessed field `x`"
}

func testElemWrongBranch(t *element) int {
	if t.ptr {
		return 0
	}
	return t.Elem().x // want "result 0 of `Elem\\(\\)` accessed field `x`"
}

func testElemWrongField(t *element) int {
	if t.other {
		return t.Elem().x // want "result 0 of `Elem\\(\\)` accessed field `x`"
	}
	return 0
}

func testElemWrongReceiver(t, u *element) int {
	if t.ptr {
		return u.Elem().x // want "result 0 of `Elem\\(\\)` accessed field `x`"
	}
	return 0
}

func testElemChangedField(t *element) int {
	if t.ptr {
		v := t.Elem()
		t.ptr = false
		_ = v.x
		return t.Elem().x // want "result 0 of `Elem\\(\\)` accessed field `x`"
	}
	return 0
}

// The explicit nil check still guards the second call.
func testCheckedElem(t *element) int {
	if t.ptr && t.Elem() != nil {
		return t.Elem().x
	}
	return 0
}

func testElemAfterJoin(t *element, skip bool) int {
	if !skip && !t.ptr {
		return 0
	}
	return t.Elem().x // want "result 0 of `Elem\\(\\)` accessed field `x`"
}

func (t *element) reset() *element {
	t.ptr = false
	if t.ptr {
		return t
	}
	return nil
}

func testElemMutatingMethod(t *element) int {
	if t.ptr {
		return t.reset().x // want "result 0 of `reset\\(\\)` accessed field `x`"
	}
	return 0
}
