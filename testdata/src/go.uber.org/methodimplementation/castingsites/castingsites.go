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
This is a test for the places, other than plain function bodies, where an interface and its concrete
implementation can be witnessed: method expression calls, package-level declarations, tuple-valued
variable initializers, and bodyless declarations, which must be skipped rather than crash the
analysis.
*/

package castingsites

// a method expression passes the receiver as its first argument, but the receiver is not one of the
// method's parameters, so it must not be matched against the interface-typed parameter
type methodExprI interface {
	get() *int
}

type methodExprS struct{}

func (*methodExprS) get() *int {
	return nil
}

type methodExprRecv struct{}

func (methodExprRecv) consume(i methodExprI) {
	_ = *i.get() //want "returned as result"
}

func testMethodExpr() {
	methodExprRecv.consume(methodExprRecv{}, &methodExprS{})
}

// the same call with the method expression written in parentheses
type parenExprI interface {
	get() *int
}

type parenExprS struct{}

func (*parenExprS) get() *int {
	return nil
}

type parenExprRecv struct{}

func (parenExprRecv) consume(i parenExprI) {
	_ = *i.get() //want "returned as result"
}

func testParenMethodExpr() {
	(parenExprRecv.consume)(parenExprRecv{}, &parenExprS{})
}

// The receiver argument is the only conversion from *receiverS to receiverI.
type receiverI interface {
	get(int) *int
}

type receiverS struct{}

func (*receiverS) get(int) *int {
	return nil
}

func testInterfaceMethodExpr(i receiverI) {
	_ = receiverI.get(&receiverS{}, 1)
	_ = *i.get(1) //want "returned as result"
}

// a package-level declaration witnesses an affiliation just like a local one
type pkgLevelI interface {
	get() *int
}

type pkgLevelS struct{}

func (*pkgLevelS) get() *int {
	return nil
}

var pkgLevel pkgLevelI = &pkgLevelS{}

func testPackageLevel() {
	_ = *pkgLevel.get() //want "returned as result"
}

// a single initializer declaring several interface values
type tupleInitI interface {
	get() *int
}

type tupleInitS struct{}

func (*tupleInitS) get() *int {
	return nil
}

func tupleInitPair() (*tupleInitS, *tupleInitS) {
	return &tupleInitS{}, &tupleInitS{}
}

func testTupleInit() {
	// both names are declared by the single initializer; one dereference is enough to show that the
	// affiliation was recorded for the pair
	var tupleInitA, tupleInitB tupleInitI = tupleInitPair()
	_, _ = tupleInitA, tupleInitB
	_ = *tupleInitA.get() //want "returned as result"
}

// a declaration without a body, as used for assembly implementations, has no casting sites
func bodylessExternal()

// a single result field can declare several results, so return expressions must be matched against
// the flattened result signature by position, not against the fields
type groupedResultI interface {
	get() *int
}

type groupedResultS struct{}

func (*groupedResultS) get() *int {
	return nil
}

type groupedResultJ interface {
	get() *int
}

type groupedResultT struct{}

func (*groupedResultT) get() *int {
	return nil
}

func groupedResults() (a, b groupedResultI, c groupedResultJ) {
	return nil, &groupedResultS{}, &groupedResultT{}
}

func testGroupedResults() {
	_, _, c := groupedResults()
	_ = *c.get() //want "returned as result"
}

// a single return expression may carry a tuple, and each element must be matched against its own
// result position
type tupleReturnI interface {
	get() *int
}

type tupleReturnS struct{}

func (*tupleReturnS) get() *int {
	return nil
}

func tupleReturnPair() (*tupleReturnS, *tupleReturnS) {
	return &tupleReturnS{}, &tupleReturnS{}
}

func tupleReturns() (tupleReturnI, tupleReturnI) {
	return tupleReturnPair()
}

func testTupleReturn() {
	a, _ := tupleReturns()
	_ = *a.get() //want "returned as result"
}
