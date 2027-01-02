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

package errorreturn

import "go.uber.org/errorreturn/upstream"

type dummyCallback struct{}

func (dcb dummyCallback) GetErrorObj() error {
	return nil
}

func foo() {
	// False negative case! The reason why the error here does not get reported here is because when analyzing package `upstream`,
	// the non-error trigger for function `problem` is removed by `FilterTriggersForErrorReturn`. Why? Because the annotation site
	// `Result 0 of GetErrorObj` is found to be `Undetermined`, really unknown in this case, since `upstream` does not have the
	// implementation of `GetErrorObj`. The compute function passed to `FilterTriggersForErrorReturn` in`inferred_annotation_map.go`
	// treats all undetermined sites to be non-nil. This is actually a fair assumption based on the understanding that the
	// inference algorithm does not propagate non-nil forward, meaning that the sites are interpreted as "nonnil-hence-left-undetermined".
	// Now when analyzing `downstream.go`, NilAway will indeed realize that `Callback.GetErrorObj()` should be nilable, but by that point,
	// the function `problem` will never be analyzed again, and the error goes unreported.
	//
	// We are leaving this case as a known limitation in NilAway, since we believe this coding pattern to be rare in practice.
	// (This issue is tracked in

	_ = *upstream.EntryPoint(&dummyCallback{}) // error should be reported here
}

// Issue #365: the result is non-nil on every return path, including the
// path that also returns an error, so ignoring the error and dereferencing
// the result in another package must not be reported.
func testAlwaysNonNilResultWithErrorFromOtherPackage() {
	x, _ := upstream.NewNonNilResult(1)
	print(x.V)
}

func testAlwaysNonNilResultWithUnknownErrorFromOtherPackage(err error) {
	x, _ := upstream.NewNonNilResultWithUnknownError(1, err)
	print(x.V)
}

func testAlwaysNonNilNamedReturnResultWithErrorFromOtherPackage() {
	x, _ := upstream.NewNonNilResultNamedReturn(1)
	print(x.V)
}

func testAlwaysNonNilMethodResultWithErrorFromOtherPackage() {
	x, _ := upstream.Factory{}.NewNonNilResult(1)
	print(x.V)
}

func testAlwaysSafeConclusionIsPerResultSite() {
	x, y, _ := upstream.NewNonNilAndPossiblyNilResults(1)
	print(x.V)
	print(y.V) //want "result 1 of `NewNonNilAndPossiblyNilResults\\(\\)` lacking guarding"
}

// Control case: the result can be nil when an error is returned, so the
// unguarded dereference must still be reported.
func testPossiblyNilResultWithErrorFromOtherPackage() {
	x, _ := upstream.NewPossiblyNilResult(1)
	print(x.V) //want "result 0 of `NewPossiblyNilResult\\(\\)` lacking guarding"
}

// Boolean-return regression case: NewResultWithOk can return (nil, true)
// because its ok value is not a compile-time constant on that path, so this
// dereference must still be reported even though ok was checked. Propagating
// an always-safe conclusion for ok-returning functions would hide it.
func testPossiblyNilResultWithOkFromOtherPackage() {
	x, ok := upstream.NewResultWithOk(0)
	if !ok {
		return
	}
	print(x.V) //want "literal `nil` returned from `NewResultWithOk\\(\\)`"
}

// The callback can return a nil result, so this dereference must be
// reported even though the other return path is non-nil.
func testResultViaCallbackFromOtherPackage(cb func() (*upstream.Result, error)) {
	x, _ := upstream.NewResultViaCallback(1, cb)
	print(x.V) //want "result 0 of `NewResultViaCallback\\(\\)` lacking guarding"
}

// The bare return yields a nil blank named result, so this dereference
// must be reported.
func testBlankNamedResultFromOtherPackage() {
	x, _ := upstream.NewResultWithBlankNamedResult(1)
	print(x.V) //want "result 0 of `NewResultWithBlankNamedResult\\(\\)` lacking guarding"
}

// The deferred closure overwrites the named result with nil, so this
// dereference must be reported.
func testDeferredMutationResultFromOtherPackage() {
	x, _ := upstream.NewResultWithDeferredMutation(1)
	print(x.V) //want "result 0 of `NewResultWithDeferredMutation\\(\\)` lacking guarding"
}

// The result is annotated nonnil and is non-nil on every return path,
// including the error path, so ignoring the error must not be reported.
func testAnnotatedNonNilResultFromOtherPackage() {
	x, _ := upstream.NewAnnotatedNonNilResult(1)
	print(x.V)
}

// Same deferred-mutation case with explicit returns.
func testDeferredMutationExplicitReturnFromOtherPackage() {
	x, _ := upstream.NewResultWithDeferredMutationExplicitReturn(1)
	print(x.V) //want "result 0 of `NewResultWithDeferredMutationExplicitReturn\\(\\)` lacking guarding"
}

// The synchronous closure completes before the explicit return assigns the
// non-nil result, so ignoring the error must not be reported.
func testSyncClosureMutationExplicitReturnFromOtherPackage() {
	x, _ := upstream.NewResultWithSyncClosureMutationExplicitReturn(1)
	print(x.V)
}

// The synchronous closure nils the named result before the bare return, so
// this dereference must be reported.
func testSyncClosureMutationBareReturnFromOtherPackage() {
	x, _ := upstream.NewResultWithSyncClosureMutationBareReturn(1)
	print(x.V) //want "result 0 of `NewResultWithSyncClosureMutationBareReturn\\(\\)` lacking guarding"
}

// Same synchronous-closure case returning the named result explicitly.
func testSyncClosureMutationNamedReturnFromOtherPackage() {
	x, _ := upstream.NewResultWithSyncClosureMutationNamedReturn(1)
	print(x.V) //want "result 0 of `NewResultWithSyncClosureMutationNamedReturn\\(\\)` lacking guarding"
}

// The inner closure is invoked immediately, but inside a deferred closure,
// so it still runs after the return values are set and this dereference
// must be reported.
func testNestedSyncClosureInDeferredMutationFromOtherPackage() {
	x, _ := upstream.NewResultWithNestedSyncClosureInDeferredMutation(1)
	print(x.V) //want "result 0 of `NewResultWithNestedSyncClosureInDeferredMutation\\(\\)` lacking guarding"
}

// The deferred closure runs when the synchronous closure returns, before the
// explicit return assigns the non-nil result, so ignoring the error must not
// be reported.
func testDeferredClosureInSyncClosureMutationFromOtherPackage() {
	x, _ := upstream.NewResultWithDeferredClosureInSyncClosureMutation(1)
	print(x.V)
}

// The closure launched with go can overwrite the named result after the
// return values are set, so this dereference must be reported.
func testGoClosureMutationFromOtherPackage() {
	x, _ := upstream.NewResultWithGoClosureMutation(1)
	print(x.V) //want "result 0 of `NewResultWithGoClosureMutation\\(\\)` lacking guarding"
}

// The deferred closure overwrites the named result through a parenthesized
// assignment target, so this dereference must be reported.
func testParenthesizedDeferredMutationFromOtherPackage() {
	x, _ := upstream.NewResultWithParenthesizedDeferredMutation(1)
	print(x.V) //want "result 0 of `NewResultWithParenthesizedDeferredMutation\\(\\)` lacking guarding"
}

// The deferred closure overwrites the named result through a pointer taken
// with a parenthesized address operand, so this dereference must be
// reported.
func testParenthesizedAddressTakenResultFromOtherPackage() {
	x, _ := upstream.NewResultWithParenthesizedAddressTakenResult(1)
	print(x.V) //want "result 0 of `NewResultWithParenthesizedAddressTakenResult\\(\\)` lacking guarding"
}

// The synchronous closure nils the named result and the return expression
// reads it through a conversion, so this dereference must be reported.
func testSyncClosureMutationConvertedReturnFromOtherPackage() {
	x, _ := upstream.NewResultWithSyncClosureMutationConvertedReturn(1)
	print(x.V) //want "result 0 of `NewResultWithSyncClosureMutationConvertedReturn\\(\\)` lacking guarding"
}

// The synchronous closure nils the named result, but the return expression
// converts a fresh allocation, so ignoring the error must not be reported.
func testSyncClosureMutationConvertedFreshReturnFromOtherPackage() {
	x, _ := upstream.NewResultWithSyncClosureMutationConvertedFreshReturn(1)
	print(x.V)
}

// Fresh allocation containing the mutated named result: must not be reported.
func testSyncClosureMutationFreshContainingReturnFromOtherPackage() {
	x, _ := upstream.NewResultWithSyncClosureMutationFreshContainingReturn(1)
	print(x.V)
}

// The synchronous closure nils the named result and the return expression
// passes it through a type assertion, so this dereference must be reported.
func testSyncClosureMutationTypeAssertReturnFromOtherPackage() {
	x, _ := upstream.NewResultWithSyncClosureMutationTypeAssertReturn(1)
	print(x.V) //want "result 0 of `NewResultWithSyncClosureMutationTypeAssertReturn\\(\\)` lacking guarding"
}
