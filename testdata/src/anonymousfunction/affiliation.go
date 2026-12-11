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
This is a test for checking that affiliations witnessed inside anonymous functions generate the
same interface-implementation nilability checks as affiliations witnessed in top-level functions.
*/

package anonymousfunction

type AffI interface {
	get() *int
}

type AffS struct{}

func (AffS) get() *int {
	return nil
}

type SafeI interface {
	get() *int
}

type SafeS struct {
	i int
}

func (s *SafeS) get() *int {
	return &s.i
}

func testAffiliationReturnInAnonFunc() {
	// affiliation witnessed in the return statement of an anonymous function: its results must be
	// matched against the anonymous function's own signature, not the enclosing function's
	f := func() AffI {
		return &AffS{}
	}
	v := f()
	_ = *v.get() //want "returned as result"
}

func testAffiliationAssignInAnonFunc() {
	f := func() {
		// affiliation witnessed in an assignment inside an anonymous function; the implementation
		// always returns nonnil, so the dereference below is safe
		var i SafeI = &SafeS{}
		_ = *i.get()
	}
	f()
}

// a distinct interface-implementation pair for the nested case: NilAway caches each affiliation
// pair once per package, so reusing AffI/AffS here would not produce new triggers
type NestedI interface {
	get() *int
}

type NestedS struct{}

func (NestedS) get() *int {
	return nil
}

func testAffiliationNestedAnonFunc() {
	// nested anonymous functions: the affiliation is witnessed two levels deep
	f := func() func() NestedI {
		return func() NestedI {
			return &NestedS{}
		}
	}
	v := f()()
	_ = *v.get() //want "returned as result"
}

// a fresh pair again: the method expression call below is the only place where this affiliation is
// witnessed in the package
type MethExprI interface {
	get() *int
}

type MethExprS struct{}

func (*MethExprS) get() *int {
	return nil
}

// methExprRecv does not implement MethExprI, so the receiver argument alone cannot witness the
// affiliation
type methExprRecv struct{}

func (methExprRecv) consume(i MethExprI) {
	_ = *i.get() //want "returned as result"
}

func testAffiliationMethodExpr() {
	// in a method expression call the first argument is the receiver, which is not a parameter of
	// the method: the interface-typed parameter must be matched against &MethExprS{}
	methExprRecv.consume(methExprRecv{}, &MethExprS{})
}

// a fresh pair again: the package-level declaration below is the only witness of this affiliation
type PkgInitI interface {
	get() *int
}

type PkgInitS struct{}

func (*PkgInitS) get() *int {
	return nil
}

// package-level declarations can witness an affiliation just like local ones
var pkgInitI PkgInitI = &PkgInitS{}

func testAffiliationPackageLevelInit() {
	_ = *pkgInitI.get() //want "returned as result"
}

// a bodyless declaration has no body to walk: the analyzer must skip it instead of panicking
func bodylessExternal()

// a fresh pair again: the tuple-valued declaration below is the only witness of this affiliation
type TupleInitI interface {
	get() *int
}

type TupleInitS struct{}

func (*TupleInitS) get() *int {
	return nil
}

func tupleInitPair() (*TupleInitS, *TupleInitS) {
	return &TupleInitS{}, &TupleInitS{}
}

func testAffiliationTupleVarInit() {
	// one initializer declaring two interface values: each result must be matched against the type
	var a, b TupleInitI = tupleInitPair()
	_ = *a.get() //want "returned as result"
	_ = b
}
